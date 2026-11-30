package engine

import (
	"context"
	"sync"
	"testing"

	"github.com/nahoomg/crosscheck/internal/lane"
	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

// flakyRunner fails the first run of each commit and passes every later
// one, or fails every run when always is set.
type flakyRunner struct {
	mu     sync.Mutex
	always bool
	seen   map[string]int
}

func (f *flakyRunner) Run(_ context.Context, _ string, commit string) (lane.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen[commit]++
	if f.always || f.seen[commit] == 1 {
		return lane.Result{ExitCode: 1, Output: "intermittent failure\n"}, nil
	}
	return lane.Result{Passed: true}, nil
}

func (f *flakyRunner) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.seen {
		n += c
	}
	return n
}

func TestAC3_4_FlakyRetryMarksFlaky(t *testing.T) {
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	testutil.WriteFile(t, a, "a.txt", "a\n")

	cfg := testConfig()
	e := newEngine(t, repo.Dir, cfg)
	fr := &flakyRunner{seen: map[string]int{}}
	e.runner = fr
	st := tick(t, e)
	c := byLabel(t, st, "feat-a", "main")
	if c.Kind != state.KindClean || !c.Flaky {
		t.Fatalf("base cell %+v, want clean with flaky set", c)
	}
	// One agent: the all-in merge is the base merge, so one check, retried once.
	if fr.total() != 2 {
		t.Fatalf("%d runs, want the failing run and its retry", fr.total())
	}
	if !hasFlakyPass(st) {
		t.Fatal("no cell would show flaky?")
	}

	cfg.FlakyRetry = false
	e = newEngine(t, repo.Dir, cfg)
	e.runner = &flakyRunner{seen: map[string]int{}}
	if c := byLabel(t, tick(t, e), "feat-a", "main"); c.Kind != state.KindCheckFail || c.Flaky {
		t.Fatalf("without flaky_retry: %+v, want check_fail", c)
	}

	e = newEngine(t, repo.Dir, testConfig())
	always := &flakyRunner{always: true, seen: map[string]int{}}
	e.runner = always
	if c := byLabel(t, tick(t, e), "feat-a", "main"); c.Kind != state.KindCheckFail || c.Flaky {
		t.Fatalf("a consistent failure: %+v, want check_fail", c)
	}
	if always.total() != 2 {
		t.Fatalf("%d runs for a consistent failure, want 2", always.total())
	}
}

// hasFlakyPass reports whether any cell would show "flaky?": a clean cell
// with the flaky flag (SPEC §4.5).
func hasFlakyPass(st state.State) bool {
	for _, c := range st.Cells {
		if c.Kind == state.KindClean && c.Flaky {
			return true
		}
	}
	return false
}
