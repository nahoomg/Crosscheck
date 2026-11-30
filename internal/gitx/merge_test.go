package gitx_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

func TestMergeTreeCleanAndConflict(t *testing.T) {
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	b := testutil.AddWorktree(t, repo, "feat-b")
	c := testutil.AddWorktree(t, repo, "feat-c")
	testutil.WriteFile(t, a, "README.md", "a's line\n")
	shaA := testutil.Commit(t, a, "a edits README")
	testutil.WriteFile(t, b, "README.md", "b's line\n")
	shaB := testutil.Commit(t, b, "b edits README")
	testutil.WriteFile(t, c, "other.txt", "c's file\n")
	shaC := testutil.Commit(t, c, "c adds a file")

	r := open(t, repo.Dir)
	ctx := context.Background()
	clean, err := r.MergeTree(ctx, shaA, shaC)
	if err != nil {
		t.Fatal(err)
	}
	if !clean.Clean || len(clean.Conflicts) != 0 {
		t.Fatalf("a+c = %+v, want clean", clean)
	}
	files := testutil.Git(t, repo.Dir, "ls-tree", "--name-only", clean.Tree)
	if files != "README.md\nother.txt" {
		t.Fatalf("merged tree files = %q", files)
	}
	conflict, err := r.MergeTree(ctx, shaA, shaB)
	if err != nil {
		t.Fatal(err)
	}
	if conflict.Clean || !slices.Equal(conflict.Conflicts, []string{"README.md"}) {
		t.Fatalf("a+b = %+v, want a conflict in README.md", conflict)
	}

	merge, err := r.CommitTree(ctx, clean.Tree, []string{shaA, shaC}, "crosscheck merge")
	if err != nil {
		t.Fatal(err)
	}
	if parents := testutil.Git(t, repo.Dir, "log", "-1", "--format=%P", merge); parents != shaA+" "+shaC {
		t.Fatalf("parents = %q", parents)
	}
	base, err := r.MergeBase(ctx, shaA, shaC)
	if err != nil {
		t.Fatal(err)
	}
	if want := testutil.Git(t, repo.Dir, "rev-parse", "main"); base != want {
		t.Fatalf("merge base = %s, want %s", base, want)
	}
	if ok, err := r.IsAncestor(ctx, base, shaA); err != nil || !ok {
		t.Fatalf("IsAncestor(base, a) = %v, %v", ok, err)
	}
	if ok, err := r.IsAncestor(ctx, shaA, shaB); err != nil || ok {
		t.Fatalf("IsAncestor(a, b) = %v, %v", ok, err)
	}
	if _, err := r.MergeTree(ctx, shaA, "no-such-rev"); err == nil {
		t.Fatal("merge with a bad revision succeeded")
	}
}

func TestUpdateRefCASFailsWhenMoved(t *testing.T) {
	repo := testutil.NewRepo(t)
	r := open(t, repo.Dir)
	ctx := context.Background()
	first, err := r.RevParse(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, repo.Dir, "two.txt", "2\n")
	second := testutil.Commit(t, repo.Dir, "second")
	testutil.Git(t, repo.Dir, "branch", "target", first)

	if err := r.UpdateRefCAS(ctx, "refs/heads/target", second, first); err != nil {
		t.Fatalf("CAS from the right value: %v", err)
	}
	err = r.UpdateRefCAS(ctx, "refs/heads/target", first, first)
	if !errors.Is(err, gitx.ErrRefMoved) {
		t.Fatalf("CAS from a stale value: err = %v, want ErrRefMoved", err)
	}
	if got := testutil.Git(t, repo.Dir, "rev-parse", "target"); got != second {
		t.Fatalf("target = %s after failed CAS, want %s", got, second)
	}
	if _, err := r.RevParse(ctx, "does-not-exist"); err == nil {
		t.Fatal("RevParse resolved a missing ref")
	}
}

func TestChangedFilesAndLogSubjects(t *testing.T) {
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	testutil.WriteFile(t, a, "lib/user.sh", "x\n")
	testutil.WriteFile(t, a, "bin/new.sh", "y\n")
	testutil.Commit(t, a, "first")
	testutil.Git(t, a, "mv", "README.md", "README.txt")
	tip := testutil.Commit(t, a, "second")
	// Base moves on with a file the agent never touched.
	testutil.WriteFile(t, repo.Dir, "base-only.txt", "z\n")
	base := testutil.Commit(t, repo.Dir, "base moves")

	r := open(t, repo.Dir)
	ctx := context.Background()
	files, err := r.ChangedFiles(ctx, base, tip)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"README.md", "README.txt", "bin/new.sh", "lib/user.sh"}; !slices.Equal(files, want) {
		t.Fatalf("changed files %q, want %q", files, want)
	}
	mergeBase, err := r.MergeBase(ctx, base, tip)
	if err != nil {
		t.Fatal(err)
	}
	subjects, err := r.LogSubjects(ctx, mergeBase, tip, 3, false)
	if err != nil || !slices.Equal(subjects, []string{"second", "first"}) {
		t.Fatalf("subjects %q, %v", subjects, err)
	}
	if none, err := r.LogSubjects(ctx, tip, tip, 3, false); err != nil || none != nil {
		t.Fatalf("empty range: %q, %v", none, err)
	}
	testutil.Git(t, repo.Dir, "merge", "-q", "--no-ff", "-m", "Merge branch 'feat-a'", "feat-a")
	merged := testutil.Git(t, repo.Dir, "rev-parse", "HEAD")
	if fp, err := r.LogSubjects(ctx, base, merged, 3, true); err != nil || !slices.Equal(fp, []string{"Merge branch 'feat-a'"}) {
		t.Fatalf("first-parent subjects %q, %v", fp, err)
	}
}
