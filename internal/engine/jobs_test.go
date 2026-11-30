package engine

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nahoomg/crosscheck/internal/config"
	"github.com/nahoomg/crosscheck/internal/demo"
	"github.com/nahoomg/crosscheck/internal/lane"
	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

// demoEngine builds the SPEC §12 demo repository, runs the given steps and
// returns an engine on DIR/main with the demo's own configuration.
func demoEngine(t *testing.T, steps ...string) (string, *Engine) {
	t.Helper()
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range append([]string{"setup"}, steps...) {
		if err := demo.Step(ctx, step, dir); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.Load(filepath.Join(dir, "main", config.FileName))
	if err != nil {
		t.Fatal(err)
	}
	return dir, newEngine(t, filepath.Join(dir, "main"), cfg)
}

func TestAllInFailsOnDemoScenario(t *testing.T) {
	dir, e := demoEngine(t, "rename", "use-old")
	st := tick(t, e)
	// The engine never writes to an agent's worktree.
	if got := testutil.Git(t, filepath.Join(dir, "feat-b"), "status", "--short"); got != "?? bin/invoice.sh" {
		t.Fatalf("feat-b status %q after a cycle", got)
	}
	if got := testutil.Git(t, filepath.Join(dir, "feat-a"), "status", "--short"); got != "M bin/welcome.sh\n M lib/user.sh" {
		t.Fatalf("feat-a status %q after a cycle", got)
	}
	if st.AllIn.Result != state.ResultFail || len(st.AllIn.Members) != 2 {
		t.Fatalf("all-in %+v, want a failure of both agents", st.AllIn)
	}
	if st.AllIn.Summary != "sh check.sh exited 127" {
		t.Fatalf("all-in summary %q", st.AllIn.Summary)
	}
	for _, w := range []string{"feat-a", "feat-b"} {
		if c := byLabel(t, st, w, "main"); c.Kind != state.KindClean || c.Summary != "sh check.sh passed" {
			t.Fatalf("%s base cell %+v, want clean", w, c)
		}
	}
	if c := byLabel(t, st, "feat-a", "feat-b"); c.Kind == state.KindTextConflict {
		t.Fatal("git reported a text conflict; the demo's conflict is semantic")
	}
}

func TestTickRecordsPassingChecks(t *testing.T) {
	_, e := demoEngine(t)
	st := tick(t, e)
	if st.AllIn.Result != state.ResultPass {
		t.Fatalf("all-in %+v, want a pass", st.AllIn)
	}
	for _, c := range st.Cells {
		if c.Kind != state.KindClean {
			t.Fatalf("cell %+v isn't clean", c)
		}
	}
}

// recordingRunner passes every check and records the commits it ran.
type recordingRunner struct {
	mu      sync.Mutex
	commits []string
}

func (r *recordingRunner) Run(_ context.Context, _ string, commit string) (lane.Result, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.commits = append(r.commits, commit)
	return lane.Result{Passed: true}, nil
}

func TestJobsRunInPriorityOrder(t *testing.T) {
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	b := testutil.AddWorktree(t, repo, "feat-b")
	testutil.WriteFile(t, a, "a.txt", "a\n")
	testutil.WriteFile(t, b, "b.txt", "b\n")
	e := newEngine(t, repo.Dir, testConfig())
	rec := &recordingRunner{}
	e.runner = rec

	s := e.newScheduler()
	ctx := context.Background()
	if err := s.discover(ctx, nil); err != nil {
		t.Fatal(err)
	}
	s.snapshotNow(ctx)
	m := s.plan(ctx)
	for len(s.jobs) > 0 {
		s.handleDone(<-s.results)
		m = s.plan(ctx)
	}
	want := []string{m.allIn.commit, m.bases[s.order[0]].commit, m.bases[s.order[1]].commit}
	if !slices.Equal(rec.commits, want) {
		t.Fatalf("ran %v, want all-in first, then base cells in path order %v", rec.commits, want)
	}
	// Results are memoized: planning again starts nothing.
	s.plan(ctx)
	if len(s.jobs) != 0 || len(rec.commits) != 3 {
		t.Fatalf("a second plan reran checks: %v", rec.commits)
	}
}

// blockingRunner holds every check until it's cancelled, and reports each
// start and cancellation.
type blockingRunner struct {
	started   chan string
	cancelled chan string
}

func (r *blockingRunner) Run(ctx context.Context, _ string, commit string) (lane.Result, error) {
	r.started <- commit
	<-ctx.Done()
	r.cancelled <- commit
	return lane.Result{}, ctx.Err()
}

func receive(t *testing.T, ch <-chan string, what string) string {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		return ""
	}
}

// TestCancelOnGenerationBump uses real git, so it runs in real time with
// deadlines rather than in a synctest bubble.
func TestCancelOnGenerationBump(t *testing.T) {
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	testutil.AddWorktree(t, repo, "feat-b")
	testutil.WriteFile(t, a, "a.txt", "first\n")
	e := newEngine(t, repo.Dir, testConfig())
	br := &blockingRunner{started: make(chan string, 4), cancelled: make(chan string, 4)}
	e.runner = br

	s := e.newScheduler()
	ctx := context.Background()
	if err := s.discover(ctx, nil); err != nil {
		t.Fatal(err)
	}
	s.snapshotNow(ctx)
	m1 := s.plan(ctx)
	if got := receive(t, br.started, "the all-in check"); got != m1.allIn.commit {
		t.Fatalf("started %s, want the all-in %s", got, m1.allIn.commit)
	}
	idA := s.order[0]
	gen := s.agents[idA].gen

	// feat-a changes: its next snapshot is a new generation.
	testutil.WriteFile(t, a, "a.txt", "second\n")
	s.snapshotNow(ctx)
	if s.agents[idA].gen != gen+1 {
		t.Fatalf("generation %d, want %d", s.agents[idA].gen, gen+1)
	}
	m2 := s.plan(ctx)
	if got := receive(t, br.cancelled, "the stale check to be cancelled"); got != m1.allIn.commit {
		t.Fatalf("cancelled %s, want the old all-in %s", got, m1.allIn.commit)
	}
	s.handleDone(<-s.results) // the cancelled job reports back; its result is dropped
	if _, ok := s.memo[m1.allIn.tree]; ok {
		t.Fatal("a cancelled job's result was kept")
	}
	s.plan(ctx)
	if got := receive(t, br.started, "the new all-in check"); got != m2.allIn.commit || got == m1.allIn.commit {
		t.Fatalf("started %s, want the new all-in %s", got, m2.allIn.commit)
	}
	s.stopJobs()
}

func TestRunPublishesToSubscribers(t *testing.T) {
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	cfg := testConfig()
	cfg.Poll, cfg.Debounce = 20*time.Millisecond, 50*time.Millisecond
	e := newEngine(t, repo.Dir, cfg)
	e.runner = &recordingRunner{}
	updates := e.Subscribe()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	waitFor := func(what string, cond func(state.State) bool) state.State {
		t.Helper()
		deadline := time.After(10 * time.Second)
		for {
			select {
			case st := <-updates:
				if cond(st) {
					return st
				}
			case <-deadline:
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	waitFor("a passing all-in", func(st state.State) bool { return st.AllIn.Result == state.ResultPass })
	testutil.WriteFile(t, a, "new.txt", "edit\n")
	st := waitFor("the edit's snapshot to pass", func(st state.State) bool {
		return len(st.Worktrees) == 1 && st.Worktrees[0].Gen == 2 && st.AllIn.Result == state.ResultPass
	})
	if c := st.Cells[0]; c.Kind != state.KindClean || !slices.Equal(c.Files, []string{"new.txt"}) {
		t.Fatalf("base cell %+v", c)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if onDisk, err := e.store.Read(); err != nil || onDisk.Worktrees[0].Gen != 2 {
		t.Fatalf("state file %+v, %v", onDisk.Worktrees, err)
	}
}

func TestLateSubscriberGetsTheLatestState(t *testing.T) {
	repo := testutil.NewRepo(t)
	testutil.AddWorktree(t, repo, "feat-a")
	e := newEngine(t, repo.Dir, testConfig())
	e.runner = &recordingRunner{}
	early := e.Subscribe()
	if err := e.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := <-early
	select {
	case got := <-e.Subscribe():
		if !got.UpdatedAt.Equal(want.UpdatedAt) || got.AllIn.Result != state.ResultPass {
			t.Fatalf("late subscriber got %+v, want the latest state", got.AllIn)
		}
	default:
		t.Fatal("a late subscriber got nothing until the next change")
	}
}
