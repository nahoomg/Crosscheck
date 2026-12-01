package gitx_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

func worktree(t testing.TB, r *gitx.Repo, path string) gitx.Worktree {
	t.Helper()
	wts, err := r.Worktrees(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range wts {
		if w.Path == path {
			return w
		}
	}
	t.Fatalf("no worktree at %s in %+v", path, wts)
	return gitx.Worktree{}
}

// fileState captures what AC1.1 says must not change.
type fileState struct {
	index  []byte
	mtime  time.Time
	status string
}

func captureState(t *testing.T, wt string) fileState {
	t.Helper()
	indexPath := testutil.Git(t, wt, "rev-parse", "--path-format=absolute", "--git-path", "index")
	b, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	return fileState{index: b, mtime: fi.ModTime(), status: testutil.Git(t, wt, "--no-optional-locks", "status", "--porcelain=v1")}
}

func TestAC1_1_SnapshotDoesNotTouchWorktree(t *testing.T) {
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	testutil.AddWorktree(t, repo, "feat-b")
	testutil.WriteFile(t, a, ".gitignore", "*.log\n")
	testutil.Commit(t, a, "ignore logs")
	testutil.WriteFile(t, a, "README.md", "edited by agent a\n")
	testutil.WriteFile(t, a, "src/new.go", "package src\n")
	testutil.WriteFile(t, a, "build.log", "ignored\n")
	testutil.Git(t, a, "add", "README.md") // a staged edit as well as unstaged ones

	before := captureState(t, a)
	r := open(t, repo.Dir)
	wt := worktree(t, r, a)
	sha, err := r.Snapshot(context.Background(), wt, "crosscheck snapshot feat-a")
	if err != nil {
		t.Fatal(err)
	}

	if ref := testutil.Git(t, repo.Dir, "rev-parse", gitx.SnapshotRef(wt.ID)); ref != sha {
		t.Fatalf("snapshot ref = %s, want %s", ref, sha)
	}
	if got := testutil.Git(t, repo.Dir, "show", sha+":README.md"); got != "edited by agent a" {
		t.Fatalf("README.md in snapshot = %q", got)
	}
	if got := testutil.Git(t, repo.Dir, "show", sha+":src/new.go"); got != "package src" {
		t.Fatalf("untracked file in snapshot = %q", got)
	}
	if parent := testutil.Git(t, repo.Dir, "rev-parse", sha+"^"); parent != wt.Head {
		t.Fatalf("snapshot parent = %s, want HEAD %s", parent, wt.Head)
	}
	after := captureState(t, a)
	if !bytes.Equal(before.index, after.index) || !before.mtime.Equal(after.mtime) {
		t.Fatal("snapshot changed the worktree's index file")
	}
	if before.status != after.status {
		t.Fatalf("status changed from %q to %q", before.status, after.status)
	}
}

func TestSnapshotIncludesUntrackedAndRespectsGitignore(t *testing.T) {
	repo := testutil.NewRepo(t)
	testutil.WriteFile(t, repo.Dir, ".gitignore", "node_modules/\n*.tmp\n")
	testutil.Commit(t, repo.Dir, "ignore rules")
	testutil.WriteFile(t, repo.Dir, "lib/a b.txt", "spaced\n")
	testutil.WriteFile(t, repo.Dir, "node_modules/x/index.js", "ignored\n")
	testutil.WriteFile(t, repo.Dir, "scratch.tmp", "ignored\n")
	if err := os.Remove(filepath.Join(repo.Dir, "README.md")); err != nil {
		t.Fatal(err)
	}

	r := open(t, repo.Dir)
	sha, err := r.Snapshot(context.Background(), worktree(t, r, repo.Dir), "snap")
	if err != nil {
		t.Fatal(err)
	}
	files := strings.Split(testutil.Git(t, repo.Dir, "ls-tree", "-r", "--name-only", sha), "\n")
	if want := []string{".gitignore", "lib/a b.txt"}; !slices.Equal(files, want) {
		t.Fatalf("snapshot files = %q, want %q", files, want)
	}
}

func TestSnapshotOfCleanWorktreeIsHead(t *testing.T) {
	repo := testutil.NewRepo(t)
	r := open(t, repo.Dir)
	wt := worktree(t, r, repo.Dir)
	sha, err := r.Snapshot(context.Background(), wt, "snap")
	if err != nil {
		t.Fatal(err)
	}
	if sha != wt.Head {
		t.Fatalf("snapshot = %s, want HEAD %s", sha, wt.Head)
	}
}

func TestSnapshotIsDeterministic(t *testing.T) {
	repo := testutil.NewRepo(t)
	testutil.WriteFile(t, repo.Dir, "x.txt", "same content\n")
	r := open(t, repo.Dir)
	wt := worktree(t, r, repo.Dir)
	first, err := r.Snapshot(context.Background(), wt, "snap")
	if err != nil {
		t.Fatal(err)
	}
	// Touching the file changes its mtime but not its content.
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(repo.Dir, "x.txt"), later, later); err != nil {
		t.Fatal(err)
	}
	second, err := open(t, repo.Dir).Snapshot(context.Background(), wt, "snap")
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("same content gave %s then %s", first, second)
	}
	// Unix timestamps: newer git prints strict ISO dates in UTC as Z, older as +00:00.
	author := testutil.Git(t, repo.Dir, "log", "-1", "--format=%an <%ae> %at|%cn <%ce> %ct", first)
	if want := "crosscheck <crosscheck@localhost> 946684800|crosscheck <crosscheck@localhost> 946684800"; author != want {
		t.Fatalf("identity = %q, want %q", author, want)
	}
}

func TestSnapshotFallsBackWithoutIndexCopy(t *testing.T) {
	repo := testutil.NewRepo(t)
	testutil.WriteFile(t, repo.Dir, "README.md", "edited\n")
	testutil.WriteFile(t, repo.Dir, "new.txt", "untracked\n")
	r := open(t, repo.Dir)
	wt := worktree(t, r, repo.Dir)
	want, err := r.Snapshot(context.Background(), wt, "snap")
	if err != nil {
		t.Fatal(err)
	}

	garbage := filepath.Join(t.TempDir(), "index")
	if err := os.WriteFile(garbage, []byte("DIRC not really an index"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"copy fails":       filepath.Join(t.TempDir(), "missing-index"),
		"git rejects copy": garbage,
	} {
		got, err := r.SnapshotFrom(context.Background(), wt, "snap", src)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != want {
			t.Errorf("%s: snapshot %s, want %s", name, got, want)
		}
	}
}
