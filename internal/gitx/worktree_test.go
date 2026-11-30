package gitx_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

func TestMain(m *testing.M) { testutil.Main(m) }

func open(t testing.TB, dir string) *gitx.Repo {
	t.Helper()
	r, err := gitx.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestOpenFromLinkedWorktreeSharesCommonDir(t *testing.T) {
	repo := testutil.NewRepo(t)
	wt := testutil.AddWorktree(t, repo, "feat-a")
	main, linked := open(t, repo.Dir), open(t, wt)
	if main.CommonDir() != filepath.Join(repo.Dir, ".git") || linked.CommonDir() != main.CommonDir() {
		t.Fatalf("common dirs %q and %q, want %q", main.CommonDir(), linked.CommonDir(), filepath.Join(repo.Dir, ".git"))
	}
	if linked.TopLevel() != wt || main.StateDir() != filepath.Join(repo.Dir, ".git", "crosscheck") {
		t.Fatalf("top %q, state dir %q", linked.TopLevel(), main.StateDir())
	}
}

func TestWorktreesParsesPorcelain(t *testing.T) {
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	lane := filepath.Join(repo.Root, "lane")
	testutil.Git(t, repo.Dir, "worktree", "add", "-q", "--detach", lane)
	testutil.Git(t, repo.Dir, "worktree", "lock", "--reason", "crosscheck lane", lane)

	r := open(t, repo.Dir)
	wts, err := r.Worktrees(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(wts) != 3 {
		t.Fatalf("got %d worktrees: %+v", len(wts), wts)
	}
	head := testutil.Git(t, repo.Dir, "rev-parse", "HEAD")
	want := []gitx.Worktree{
		{ID: gitx.WorktreeID(repo.Dir), Path: repo.Dir, Head: head, Branch: "main"},
		{ID: gitx.WorktreeID(a), Path: a, Head: head, Branch: "feat-a"},
		{ID: gitx.WorktreeID(lane), Path: lane, Head: head, Detached: true, Locked: true},
	}
	for i := range want {
		if wts[i] != want[i] {
			t.Errorf("worktree %d = %+v, want %+v", i, wts[i], want[i])
		}
	}
	if wts[2].Label() != head[:7] || wts[1].Label() != "feat-a" {
		t.Errorf("labels %q, %q", wts[1].Label(), wts[2].Label())
	}
}

func TestParseWorktreesBareAndPrunable(t *testing.T) {
	out := "worktree /srv/repo.git\x00bare\x00\x00" +
		"worktree /tmp/gone\x00HEAD 0000000000000000000000000000000000000000\x00detached\x00prunable gitdir file points to non-existent location\x00\x00"
	wts, err := gitx.ParseWorktrees(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(wts) != 2 || !wts[0].Bare || !wts[1].Prunable || wts[1].Head != "" || !wts[1].Detached {
		t.Fatalf("got %+v", wts)
	}
	if wts[0].ID != gitx.WorktreeID("/srv/repo.git") || len(wts[0].ID) != 8 {
		t.Fatalf("id = %q", wts[0].ID)
	}
}

func TestStatusPorcelainV2Untracked(t *testing.T) {
	repo := testutil.NewRepo(t)
	testutil.WriteFile(t, repo.Dir, "old name.txt", "rename me\n")
	testutil.WriteFile(t, repo.Dir, "gone.txt", "delete me\n")
	testutil.Commit(t, repo.Dir, "more files")
	testutil.WriteFile(t, repo.Dir, ".gitignore", "*.log\n")
	testutil.WriteFile(t, repo.Dir, "README.md", "changed\n")
	testutil.WriteFile(t, repo.Dir, "deep/dir/new file.txt", "untracked\n")
	testutil.WriteFile(t, repo.Dir, "debug.log", "ignored\n")
	testutil.Git(t, repo.Dir, "mv", "old name.txt", "new name.txt")
	if err := os.Remove(filepath.Join(repo.Dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}

	r := open(t, repo.Dir)
	entries, err := r.Status(context.Background(), repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]gitx.StatusEntry{}
	for _, e := range entries {
		got[e.Path] = e
	}
	if len(got) != 5 {
		t.Fatalf("got %d entries: %+v", len(entries), entries)
	}
	checks := []struct {
		path string
		kind byte
		xy   string
	}{
		{"README.md", '1', ".M"},
		{"gone.txt", '1', ".D"},
		{"new name.txt", '2', "R."},
		{".gitignore", '?', "??"},
		{"deep/dir/new file.txt", '?', "??"},
	}
	for _, c := range checks {
		e, ok := got[c.path]
		if !ok || e.Kind != c.kind || e.XY != c.xy {
			t.Errorf("%s: got %+v, want kind %c xy %s", c.path, e, c.kind, c.xy)
		}
	}
	if got["new name.txt"].OrigPath != "old name.txt" {
		t.Errorf("rename source = %q", got["new name.txt"].OrigPath)
	}
	if _, ok := got["debug.log"]; ok {
		t.Error("ignored file listed")
	}
}

func TestParseStatusUnmergedAndHead(t *testing.T) {
	out := "# branch.oid 1234567890123456789012345678901234567890\x00# branch.head main\x00" +
		"u UU N... 100644 100644 100644 100644 aaa bbb ccc both.txt\x00"
	head, entries, err := gitx.ParseStatus(out)
	if err != nil {
		t.Fatal(err)
	}
	if head != "1234567890123456789012345678901234567890" || len(entries) != 1 || entries[0].Kind != 'u' || entries[0].Path != "both.txt" {
		t.Fatalf("head %q entries %+v", head, entries)
	}
	if head, _, _ := gitx.ParseStatus("# branch.oid (initial)\x00"); head != "" {
		t.Fatalf("unborn head = %q", head)
	}
	if _, _, err := gitx.ParseStatus("1 short\x00"); err == nil {
		t.Fatal("malformed line accepted")
	}
}

func TestFingerprintChangesOnEdit(t *testing.T) {
	repo := testutil.NewRepo(t)
	r := open(t, repo.Dir)
	ctx := context.Background()
	fp := func() string {
		t.Helper()
		s, err := r.Fingerprint(ctx, repo.Dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	clean := fp()
	if fp() != clean {
		t.Fatal("fingerprint unstable without changes")
	}
	testutil.WriteFile(t, repo.Dir, "a.txt", "one\n")
	edited := fp()
	if edited == clean {
		t.Fatal("new file didn't change the fingerprint")
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(repo.Dir, "a.txt"), later, later); err != nil {
		t.Fatal(err)
	}
	if fp() == edited {
		t.Fatal("modification time didn't change the fingerprint")
	}
	testutil.Commit(t, repo.Dir, "commit a")
	if got := fp(); got == clean || got == edited {
		t.Fatal("a new HEAD didn't change the fingerprint")
	}
}

func TestAC1_4_AgentsSkipLanesAndBase(t *testing.T) {
	repo := testutil.NewRepo(t)
	r := open(t, repo.Dir)
	lanes := filepath.Join(r.StateDir(), "lanes")
	a := testutil.AddWorktree(t, repo, "feat-a")
	lane := filepath.Join(lanes, "1")
	testutil.Git(t, repo.Dir, "worktree", "add", "-q", "--detach", lane)
	testutil.Git(t, repo.Dir, "worktree", "lock", "--reason", "crosscheck lane", lane)
	detached := filepath.Join(repo.Root, "spike")
	testutil.Git(t, repo.Dir, "worktree", "add", "-q", "--detach", detached)

	wts, err := r.Worktrees(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, w := range gitx.Agents(wts, lanes, "main") {
		got = append(got, w.Path)
	}
	if want := []string{a, detached}; !slices.Equal(got, want) {
		t.Fatalf("agents = %q, want %q", got, want)
	}

	// With base checked out in a linked worktree, the main worktree is an agent.
	testutil.Git(t, repo.Dir, "switch", "-q", "-c", "feat-main")
	testutil.Git(t, a, "switch", "-q", "main")
	wts, err = r.Worktrees(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got = got[:0]
	for _, w := range gitx.Agents(wts, lanes, "main") {
		got = append(got, w.Path)
	}
	if want := []string{repo.Dir, detached}; !slices.Equal(got, want) {
		t.Fatalf("agents with base in a linked worktree = %q, want %q", got, want)
	}
	bare := []gitx.Worktree{{Path: "/srv/x.git", Bare: true}, {Path: "/tmp/gone", Prunable: true}}
	if agents := gitx.Agents(bare, lanes, "main"); len(agents) != 0 {
		t.Fatalf("bare and prunable entries became agents: %+v", agents)
	}
}

func TestDetectBase(t *testing.T) {
	repo := testutil.NewRepo(t)
	r := open(t, repo.Dir)
	ctx := context.Background()
	if got := r.DetectBase(ctx); got != "main" {
		t.Fatalf("main worktree branch: got %q", got)
	}
	testutil.Git(t, repo.Dir, "switch", "-q", "-c", "trunk")
	if got := r.DetectBase(ctx); got != "trunk" {
		t.Fatalf("after switching the main worktree: got %q", got)
	}
	testutil.Git(t, repo.Dir, "update-ref", "refs/remotes/origin/develop", "HEAD")
	testutil.Git(t, repo.Dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/develop")
	if got := r.DetectBase(ctx); got != "develop" {
		t.Fatalf("with origin/HEAD: got %q", got)
	}
	testutil.Git(t, repo.Dir, "symbolic-ref", "--delete", "refs/remotes/origin/HEAD")
	testutil.Git(t, repo.Dir, "switch", "-q", "--detach")
	if got := r.DetectBase(ctx); got != "main" {
		t.Fatalf("detached main worktree: got %q", got)
	}
}
