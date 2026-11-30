package engine

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/nahoomg/crosscheck/internal/config"
	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/lane"
	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

func TestMain(m *testing.M) { testutil.Main(m) }

// testConfig is a config whose check always passes.
func testConfig() config.Config {
	c := config.Default()
	c.Check = "true"
	return c
}

// newEngine returns an engine for the repository at dir that runs checks in
// real lanes. Tests replace e.runner or e.git to fake them.
func newEngine(t *testing.T, dir string, cfg config.Config) *Engine {
	t.Helper()
	r, err := gitx.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	runner := lane.New(r, lane.Options{Check: cfg.Check, Install: cfg.Install, Lockfiles: cfg.Lockfiles, Keep: cfg.Keep, Timeout: cfg.CheckTimeout})
	return New(cfg, r, state.NewStore(r.StateDir()), runner, nil)
}

func labels(s *scheduler) []string {
	var got []string
	for _, id := range s.order {
		got = append(got, s.agents[id].wt.Label())
	}
	return got
}

func TestAC1_4_DiscoverySkipsLanesAndBase(t *testing.T) {
	repo := testutil.NewRepo(t)
	testutil.AddWorktree(t, repo, "feat-a")
	testutil.AddWorktree(t, repo, "feat-b")
	spike := filepath.Join(repo.Root, "spike")
	testutil.Git(t, repo.Dir, "worktree", "add", "-q", "--detach", spike)
	e := newEngine(t, repo.Dir, testConfig())
	ctx := context.Background()
	if err := lane.New(e.repo, lane.Options{Check: "true"}).Ensure(ctx, 2); err != nil {
		t.Fatal(err)
	}

	s := e.newScheduler()
	var started []string
	if err := s.discover(ctx, func(a *agent) { started = append(started, a.wt.Label()) }); err != nil {
		t.Fatal(err)
	}
	head := testutil.Git(t, repo.Dir, "rev-parse", "HEAD")
	want := []string{"feat-a", "feat-b", head[:7]}
	if got := labels(s); !slices.Equal(got, want) {
		t.Fatalf("agents %v, want %v (no lanes, no main worktree)", got, want)
	}
	if !slices.Equal(started, want) {
		t.Fatalf("watchers started for %v", started)
	}
	if s.baseSHA != head {
		t.Fatalf("base %s, want %s", s.baseSHA, head)
	}

	// Moving base into a linked worktree makes the main worktree an agent.
	testutil.Git(t, repo.Dir, "switch", "-q", "-c", "feat-main")
	testutil.Git(t, filepath.Join(repo.Root, "feat-a"), "switch", "-q", "main")
	if err := s.discover(ctx, nil); err != nil {
		t.Fatal(err)
	}
	// Sorted by path: Root/feat-b, Root/main, Root/spike.
	if got, want := labels(s), []string{"feat-b", "feat-main", head[:7]}; !slices.Equal(got, want) {
		t.Fatalf("agents %v, want %v", got, want)
	}
}

func TestDiscoveryStopsRemovedAgents(t *testing.T) {
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	e := newEngine(t, repo.Dir, testConfig())
	s := e.newScheduler()
	ctx := context.Background()
	stopped := false
	if err := s.discover(ctx, func(ag *agent) { ag.stop = func() { stopped = true } }); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, repo.Dir, "worktree", "remove", a)
	if err := s.discover(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if len(s.agents) != 0 || !stopped {
		t.Fatalf("agents %v, watcher stopped %v", labels(s), stopped)
	}
}

func TestDiscoveryNeedsTheBaseBranch(t *testing.T) {
	repo := testutil.NewRepo(t)
	cfg := testConfig()
	cfg.Base = "trunk"
	s := newEngine(t, repo.Dir, cfg).newScheduler()
	if err := s.discover(context.Background(), nil); err == nil || !strings.Contains(err.Error(), `"trunk"`) {
		t.Fatalf("err = %v, want one naming the missing base", err)
	}
}

func TestSnapshotEventsBumpGenerations(t *testing.T) {
	repo := testutil.NewRepo(t)
	testutil.AddWorktree(t, repo, "feat-a")
	s := newEngine(t, repo.Dir, testConfig()).newScheduler()
	if err := s.discover(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	id := s.order[0]
	a := s.agents[id]
	send := func(kind eventKind, snap string, token int) {
		s.handleEvent(event{kind: kind, id: id, token: token, snapshot: snap})
	}
	send(evSnapshot, "s1", a.token)
	send(evSnapshot, "s1", a.token) // same content: no new generation
	if a.snapshot != "s1" || a.gen != 1 {
		t.Fatalf("after s1: snapshot %q gen %d", a.snapshot, a.gen)
	}
	send(evEditing, "", a.token)
	if !a.editing {
		t.Fatal("editing not recorded")
	}
	send(evSnapshot, "s2", a.token)
	if a.snapshot != "s2" || a.gen != 2 || a.editing {
		t.Fatalf("after s2: %+v", a)
	}
	send(evSnapshot, "old", a.token-1) // from a replaced watcher
	if a.snapshot != "s2" {
		t.Fatal("an event from a replaced watcher was applied")
	}
	s.handleEvent(event{kind: evError, id: id, token: a.token, err: errors.New("worktree vanished")})
	if len(s.errs) != 1 || !strings.Contains(s.errs[0].Message, "feat-a: worktree vanished") {
		t.Fatalf("errors %+v", s.errs)
	}
}

// changingGit is a Fingerprinter whose fingerprint changes during the first
// few snapshots.
type changingGit struct {
	mu        sync.Mutex
	changes   int // how many snapshots race an edit
	fp, snaps int
}

func (c *changingGit) Fingerprint(context.Context, string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return "fp" + strings.Repeat("+", c.fp), nil
}

func (c *changingGit) Snapshot(context.Context, gitx.Worktree, string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.snaps++
	if c.snaps <= c.changes {
		c.fp++
	}
	return "snap" + strings.Repeat("+", c.snaps), nil
}

func TestSnapshotNowRetriesWhileFilesChange(t *testing.T) {
	repo := testutil.NewRepo(t)
	testutil.AddWorktree(t, repo, "feat-a")
	for _, tt := range []struct {
		changes, wantSnaps, wantErrs int
		want                         string
	}{
		{changes: 0, wantSnaps: 1, want: "snap+"},
		{changes: 2, wantSnaps: 3, want: "snap+++"},
		{changes: 5, wantSnaps: 3, want: "snap+++", wantErrs: 1},
	} {
		e := newEngine(t, repo.Dir, testConfig())
		fake := &changingGit{changes: tt.changes}
		e.git = fake
		s := e.newScheduler()
		if err := s.discover(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		s.snapshotNow(context.Background())
		a := s.agents[s.order[0]]
		if fake.snaps != tt.wantSnaps || a.snapshot != tt.want || a.gen != 1 || len(s.errs) != tt.wantErrs {
			t.Errorf("changes %d: %d snapshots, kept %q (gen %d), errors %+v", tt.changes, fake.snaps, a.snapshot, a.gen, s.errs)
		}
	}
}
