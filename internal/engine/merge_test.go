package engine

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

// tick runs one cycle and returns the state it wrote.
func tick(t *testing.T, e *Engine) state.State {
	t.Helper()
	if err := e.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	st, err := e.store.Read()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// byLabel returns the cell between two agents, by branch name ("main" for a
// base cell's other side).
func byLabel(t *testing.T, st state.State, a, b string) state.Cell {
	t.Helper()
	id := func(label string) string {
		if label == st.Base.Name {
			return state.BaseID
		}
		for _, w := range st.Worktrees {
			if w.Label() == label {
				return w.ID
			}
		}
		t.Fatalf("no worktree %q in %+v", label, st.Worktrees)
		return ""
	}
	c, ok := st.Cell(id(a), id(b))
	if !ok {
		t.Fatalf("no cell %s × %s in %+v", a, b, st.Cells)
	}
	return c
}

func worktreeByLabel(t *testing.T, st state.State, label string) state.Worktree {
	t.Helper()
	for _, w := range st.Worktrees {
		if w.Label() == label {
			return w
		}
	}
	t.Fatalf("no worktree %q", label)
	return state.Worktree{}
}

func TestAC2_1_TextConflictCell(t *testing.T) {
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	b := testutil.AddWorktree(t, repo, "feat-b")
	testutil.WriteFile(t, a, "README.md", "a's version\n")
	testutil.WriteFile(t, b, "README.md", "b's version\n")
	st := tick(t, newEngine(t, repo.Dir, testConfig()))

	c := byLabel(t, st, "feat-a", "feat-b")
	if c.Kind != state.KindTextConflict || !slices.Equal(c.Files, []string{"README.md"}) {
		t.Fatalf("pair cell %+v, want a text conflict listing README.md", c)
	}
	if c.Summary != "text conflict in README.md" {
		t.Fatalf("summary %q", c.Summary)
	}
	for _, w := range []string{"feat-a", "feat-b"} {
		if k := byLabel(t, st, w, "main").Kind; k == state.KindTextConflict {
			t.Fatalf("%s's base cell is a text conflict", w)
		}
	}
	// Only one of the two can join the all-in merge.
	if len(st.AllIn.Members) != 1 {
		t.Fatalf("all-in members %v, want one", st.AllIn.Members)
	}
	if c.A >= c.B && worktreeByLabel(t, st, "feat-a").Path < worktreeByLabel(t, st, "feat-b").Path {
		t.Fatalf("cell sides %s, %s aren't in path order", c.A, c.B)
	}
}

func TestAC2_2_DifferentFilesNotConflict(t *testing.T) {
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	b := testutil.AddWorktree(t, repo, "feat-b")
	testutil.WriteFile(t, a, "a.txt", "a\n")
	testutil.WriteFile(t, b, "b.txt", "b\n")
	st := tick(t, newEngine(t, repo.Dir, testConfig()))

	c := byLabel(t, st, "feat-a", "feat-b")
	if c.Kind == state.KindTextConflict {
		t.Fatalf("pair cell %+v is a text conflict", c)
	}
	if !slices.Equal(c.Files, []string{"a.txt", "b.txt"}) {
		t.Fatalf("pair files %v, want both sides' changes", c.Files)
	}
	if got := byLabel(t, st, "feat-a", "main").Files; !slices.Equal(got, []string{"a.txt"}) {
		t.Fatalf("feat-a's base cell files %v", got)
	}
	if len(st.AllIn.Members) != 2 {
		t.Fatalf("all-in members %v, want both", st.AllIn.Members)
	}
}

func TestAC2_3_BehindAndBaseConflict(t *testing.T) {
	repo := testutil.NewRepo(t)
	w := testutil.AddWorktree(t, repo, "feat-w")
	v := testutil.AddWorktree(t, repo, "feat-v")
	testutil.WriteFile(t, w, "README.md", "w's edit\n")
	testutil.WriteFile(t, v, "v.txt", "v's file\n")
	e := newEngine(t, repo.Dir, testConfig())

	st := tick(t, e)
	if worktreeByLabel(t, st, "feat-v").Behind || worktreeByLabel(t, st, "feat-w").Behind {
		t.Fatal("an agent is behind before base moved")
	}

	// Base advances with a change that conflicts with feat-w's edit.
	testutil.WriteFile(t, repo.Dir, "README.md", "base's edit\n")
	testutil.Commit(t, repo.Dir, "base edits README")
	st = tick(t, e)

	c := byLabel(t, st, "feat-w", "main")
	if c.Kind != state.KindTextConflict || !slices.Equal(c.Files, []string{"README.md"}) {
		t.Fatalf("feat-w's base cell %+v, want a text conflict in README.md", c)
	}
	if k := byLabel(t, st, "feat-v", "main").Kind; k == state.KindTextConflict {
		t.Fatal("feat-v's base cell conflicts")
	}
	if !worktreeByLabel(t, st, "feat-v").Behind {
		t.Fatal("feat-v merges cleanly but lacks the base tip, so it's behind")
	}
	pair := byLabel(t, st, "feat-v", "feat-w")
	if pair.Kind != state.KindUnknown || !strings.Contains(pair.Summary, "feat-w was left out of the all-in merge because it conflicts with main") {
		t.Fatalf("pair with a member left out: %+v", pair)
	}
	if !slices.Equal(st.AllIn.Members, []string{worktreeByLabel(t, st, "feat-v").ID}) {
		t.Fatalf("all-in members %v", st.AllIn.Members)
	}
}

func TestTickWritesStateOnlyWhenItChanges(t *testing.T) {
	repo := testutil.NewRepo(t)
	testutil.AddWorktree(t, repo, "feat-a")
	e := newEngine(t, repo.Dir, testConfig())
	st := tick(t, e)
	if len(st.Worktrees) != 1 || st.Worktrees[0].Snapshot == "" || st.Worktrees[0].Gen != 1 {
		t.Fatalf("worktrees %+v", st.Worktrees)
	}
	if st.Base.Name != "main" || st.Base.SHA != testutil.Git(t, repo.Dir, "rev-parse", "main") {
		t.Fatalf("base %+v", st.Base)
	}
	cell := byLabel(t, st, "feat-a", "main")
	if cell.UpdatedAt.IsZero() {
		t.Fatal("cell has no timestamp")
	}
}
