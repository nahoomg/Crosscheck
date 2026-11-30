package engine

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

// countingGit counts snapshots per worktree on top of the real repository.
type countingGit struct {
	Fingerprinter
	mu    sync.Mutex
	snaps map[string]int
}

func (c *countingGit) Snapshot(ctx context.Context, wt gitx.Worktree, msg string) (string, error) {
	c.mu.Lock()
	c.snaps[wt.Path]++
	c.mu.Unlock()
	return c.Fingerprinter.Snapshot(ctx, wt, msg)
}

func (c *countingGit) count(path string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snaps[path]
}

func (r *recordingRunner) runsOf(commit string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.commits {
		if c == commit {
			n++
		}
	}
	return n
}

func TestRecheckResnapshots(t *testing.T) {
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	b := testutil.AddWorktree(t, repo, "feat-b")
	testutil.WriteFile(t, a, "a.txt", "a\n")
	testutil.WriteFile(t, b, "b.txt", "b\n")
	cfg := testConfig()
	cfg.Poll, cfg.Debounce = 20*time.Millisecond, 50*time.Millisecond
	e := newEngine(t, repo.Dir, cfg)
	rec := &recordingRunner{}
	e.runner = rec
	cg := &countingGit{Fingerprinter: e.git, snaps: map[string]int{}}
	e.git = cg
	updates := e.Subscribe()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	var st state.State
	deadline := time.After(10 * time.Second)
	for st.AllIn.Result != state.ResultPass || len(st.Cells) != 3 || st.Cells[0].Kind != state.KindClean || st.Cells[2].Kind != state.KindClean {
		select {
		case st = <-updates:
		case <-deadline:
			t.Fatalf("no passing state: %+v", st)
		}
	}
	// Each check ran once: the all-in merge and both base merges. Watchers
	// report in any order, so tell the commits apart by their files.
	if len(rec.commits) != 3 {
		t.Fatalf("ran %d checks before the recheck, want 3", len(rec.commits))
	}
	var allIn, baseA, baseB string
	for _, c := range rec.commits {
		switch files := testutil.Git(t, repo.Dir, "ls-tree", "--name-only", c); {
		case strings.Contains(files, "a.txt") && strings.Contains(files, "b.txt"):
			allIn = c
		case strings.Contains(files, "a.txt"):
			baseA = c
		case strings.Contains(files, "b.txt"):
			baseB = c
		}
	}
	if allIn == "" || baseA == "" || baseB == "" {
		t.Fatalf("checked commits %v aren't the all-in and two base merges", rec.commits)
	}
	idA := worktreeByLabel(t, st, "feat-a").ID
	snapsA, snapsB := cg.count(a), cg.count(b)

	e.Recheck(idA)
	waitUntil := time.Now().Add(10 * time.Second)
	for rec.runsOf(allIn) < 2 || rec.runsOf(baseA) < 2 || cg.count(a) <= snapsA {
		if time.Now().After(waitUntil) {
			t.Fatalf("after Recheck: all-in ran %d times, feat-a's base %d times, feat-a snapshotted %d more times",
				rec.runsOf(allIn), rec.runsOf(baseA), cg.count(a)-snapsA)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if rec.runsOf(baseB) != 1 {
		t.Fatalf("feat-b's base check ran %d times; Recheck(feat-a) must not rerun it", rec.runsOf(baseB))
	}
	if cg.count(b) != snapsB {
		t.Fatal("Recheck(feat-a) re-snapshotted feat-b")
	}
}
