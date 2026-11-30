package gitx_test

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"testing"
	"time"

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

// settle gives the worktree at dir a warm index, as in daily use: its
// entries' timestamps are older than the index file, so git trusts them.
// Right after a checkout they share the index's second, and git re-hashes
// every such "racily clean" file to be safe.
func settle(b *testing.B, dir string) {
	b.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	past := time.Now().Add(-time.Hour)
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.Name() == ".git":
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case d.Type().IsRegular():
			return root.Chtimes(p, past, past)
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
	testutil.Git(b, dir, "update-index", "-q", "--refresh")
}

// benchmarkSnapshot snapshots a worktree with five edited files and one new
// file, after a fresh checkout or with a warm index.
func benchmarkSnapshot(b *testing.B, warm bool) {
	repo, r := bigRepo(b)
	path := testutil.AddWorktree(b, repo, "feat")
	if warm {
		settle(b, path)
	}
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

// BenchmarkSnapshot measures SPEC §7's target: a warm index.
func BenchmarkSnapshot(b *testing.B) { benchmarkSnapshot(b, true) }

// BenchmarkSnapshotFreshCheckout measures the worst case: an index written
// in the same second as every file it lists, until git next rewrites it.
func BenchmarkSnapshotFreshCheckout(b *testing.B) { benchmarkSnapshot(b, false) }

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
