// Package testutil builds throwaway git repositories for tests. Every helper
// runs git through gitx.Command, and Main gives the test process an
// environment that never reads the developer's git configuration.
package testutil

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/natnex/crosscheck/internal/gitx"
)

// GitEnv is the environment tests run git with (SPEC §9.1). The e2e test
// passes the same variables to the binary.
func GitEnv() []string {
	return []string{
		"GIT_AUTHOR_NAME=Crosscheck Test",
		"GIT_AUTHOR_EMAIL=test@crosscheck.invalid",
		"GIT_COMMITTER_NAME=Crosscheck Test",
		"GIT_COMMITTER_EMAIL=test@crosscheck.invalid",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
	}
}

// Main sets GitEnv on the test process, so code under test inherits it, and
// runs the tests. Call it from TestMain.
func Main(m *testing.M) {
	for _, kv := range GitEnv() {
		k, v, _ := strings.Cut(kv, "=")
		if err := os.Setenv(k, v); err != nil {
			panic(err) // test setup only
		}
	}
	os.Exit(m.Run())
}

// Repo is a temporary repository with its worktrees side by side.
type Repo struct {
	Root string // directory holding the main worktree and linked worktrees
	Dir  string // the main worktree, Root/main
}

// NewRepo creates Root/main on branch main with one commit containing
// README.md.
func NewRepo(t testing.TB) *Repo {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Repo{Root: root, Dir: filepath.Join(root, "main")}
	if err := os.Mkdir(r.Dir, 0o750); err != nil {
		t.Fatal(err)
	}
	Git(t, r.Dir, "init", "-q", "-b", "main")
	WriteFile(t, r.Dir, "README.md", "# test repo\n")
	Commit(t, r.Dir, "initial commit")
	return r
}

// AddWorktree adds Root/<branch> as a linked worktree on a new branch cut
// from main's HEAD, and returns its path.
func AddWorktree(t testing.TB, r *Repo, branch string) string {
	t.Helper()
	path := filepath.Join(r.Root, strings.ReplaceAll(branch, "/", "-"))
	Git(t, r.Dir, "worktree", "add", "-q", "-b", branch, path)
	return path
}

// WriteFile writes content to rel inside dir, creating parent directories.
func WriteFile(t testing.TB, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Commit stages everything in dir and commits it, returning the new SHA.
func Commit(t testing.TB, dir, msg string) string {
	t.Helper()
	Git(t, dir, "add", "-A")
	Git(t, dir, "commit", "-q", "--no-gpg-sign", "-m", msg)
	return Git(t, dir, "rev-parse", "HEAD")
}

// Git runs git in dir and returns its trimmed stdout, failing the test on
// error.
func Git(t testing.TB, dir string, args ...string) string {
	t.Helper()
	out, err := gitx.Command(context.Background(), dir, nil, args...)
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(out)
}
