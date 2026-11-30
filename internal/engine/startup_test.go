package engine

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

func TestStatePersistsAcrossTicks(t *testing.T) {
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	testutil.WriteFile(t, a, "a.txt", "a\n")
	e := newEngine(t, repo.Dir, testConfig())
	first := tick(t, e)

	// Briefs from an earlier run, as a later phase's engine writes them.
	first.AddBrief(state.Brief{Seq: 7, Worktree: first.Worktrees[0].ID, CreatedAt: first.UpdatedAt, Text: "an undelivered brief"})
	if err := e.store.Write(first); err != nil {
		t.Fatal(err)
	}
	second := tick(t, newEngine(t, repo.Dir, testConfig()))
	if len(second.Briefs) != 1 || second.Briefs[0].Seq != 7 {
		t.Fatalf("briefs %+v, want the earlier run's brief kept", second.Briefs)
	}
	// Nothing changed, so cells keep the time they last changed.
	for i, c := range second.Cells {
		if !c.UpdatedAt.Equal(first.Cells[i].UpdatedAt) {
			t.Fatalf("cell %s × %s changed time from %v to %v", c.A, c.B, first.Cells[i].UpdatedAt, c.UpdatedAt)
		}
	}
	if !second.AllIn.UpdatedAt.Equal(first.AllIn.UpdatedAt) {
		t.Fatal("unchanged all-in result got a new time")
	}
	// Snapshots are deterministic, so the same content keeps its SHA.
	if second.Worktrees[0].Snapshot != first.Worktrees[0].Snapshot {
		t.Fatal("same content, different snapshot")
	}
}

func TestStartupIgnoresUnknownVersion(t *testing.T) {
	repo := testutil.NewRepo(t)
	testutil.AddWorktree(t, repo, "feat-a")
	e := newEngine(t, repo.Dir, testConfig())
	if err := state.EnsureDir(e.store.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.store.Path(), []byte(`{"version": 2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st := tick(t, e)
	if st.Version != state.Version || len(st.Worktrees) != 1 {
		t.Fatalf("state %+v", st)
	}
	if time.Since(st.UpdatedAt) > time.Minute {
		t.Fatal("state not rewritten")
	}
}

func TestCancelledTickWritesNothing(t *testing.T) {
	repo := testutil.NewRepo(t)
	testutil.AddWorktree(t, repo, "feat-a")
	e := newEngine(t, repo.Dir, testConfig())
	first := tick(t, e)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := e.Tick(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	after, err := e.store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if !after.UpdatedAt.Equal(first.UpdatedAt) || len(after.Errors) != 0 {
		t.Fatalf("a cancelled tick wrote state: %+v", after.Errors)
	}
}
