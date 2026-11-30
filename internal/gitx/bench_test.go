package gitx_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

// bigRepo returns a repository with 5,000 committed files in 50 directories,
// the size SPEC §7's snapshot target is measured against.
func bigRepo(b *testing.B) (*testutil.Repo, *gitx.Repo) {
	b.Helper()
	repo := testutil.NewRepo(b)
	for i := range 5000 {
		testutil.WriteFile(b, repo.Dir, fmt.Sprintf("pkg%02d/file%04d.txt", i%50, i), fmt.Sprintf("line %d\n", i))
	}
	testutil.Commit(b, repo.Dir, "add 5000 files")
	return repo, open(b, repo.Dir)
}

// editFiles changes n files starting at file index from, as an agent would.
func editFiles(b *testing.B, dir string, from, n int) {
	b.Helper()
	for i := from; i < from+n; i++ {
		testutil.WriteFile(b, dir, fmt.Sprintf("pkg%02d/file%04d.txt", i%50, i), fmt.Sprintf("edited %d\n", i))
	}
}

func BenchmarkSnapshot(b *testing.B) {
	repo, r := bigRepo(b)
	path := testutil.AddWorktree(b, repo, "feat")
	editFiles(b, path, 0, 5)
	testutil.WriteFile(b, path, "new/added.txt", "new file\n")
	wt := worktree(b, r, path)
	ctx := context.Background()
	for b.Loop() {
		if _, err := r.Snapshot(ctx, wt, "crosscheck snapshot feat"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMergeTree(b *testing.B) {
	repo, r := bigRepo(b)
	a := testutil.AddWorktree(b, repo, "feat-a")
	c := testutil.AddWorktree(b, repo, "feat-b")
	editFiles(b, a, 0, 10)
	shaA := testutil.Commit(b, a, "a edits ten files")
	editFiles(b, c, 100, 10)
	shaB := testutil.Commit(b, c, "b edits ten other files")
	ctx := context.Background()
	for b.Loop() {
		res, err := r.MergeTree(ctx, shaA, shaB)
		if err != nil || !res.Clean {
			b.Fatalf("merge: %+v, %v", res, err)
		}
	}
}
