package testutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) { Main(m) }

func TestNewRepoAndWorktree(t *testing.T) {
	r := NewRepo(t)
	if got := Git(t, r.Dir, "branch", "--show-current"); got != "main" {
		t.Fatalf("branch = %q, want main", got)
	}
	if got := Git(t, r.Dir, "log", "--format=%an <%ae>", "-1"); got != "Crosscheck Test <test@crosscheck.invalid>" {
		t.Fatalf("author = %q, want the test identity", got)
	}
	wt := AddWorktree(t, r, "feat/x")
	if wt != filepath.Join(r.Root, "feat-x") {
		t.Fatalf("worktree path = %q", wt)
	}
	if got := Git(t, wt, "branch", "--show-current"); got != "feat/x" {
		t.Fatalf("worktree branch = %q, want feat/x", got)
	}
	WriteFile(t, wt, "a/b.txt", "hi\n")
	if _, err := os.Stat(filepath.Join(wt, "a", "b.txt")); err != nil {
		t.Fatal(err)
	}
	before := Git(t, wt, "rev-parse", "HEAD")
	if after := Commit(t, wt, "add b"); after == before {
		t.Fatal("Commit didn't create a commit")
	}
}
