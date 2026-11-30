package demo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nahoomg/crosscheck/internal/testutil"
)

func TestMain(m *testing.M) { testutil.Main(m) }

// checkPasses runs the demo's check.sh in dir.
func checkPasses(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "sh", "check.sh")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "all scripts ran" {
		t.Fatalf("sh check.sh in %s: %v\n%s", dir, err, out)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDemoStepsBuildScenario(t *testing.T) {
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main, a, b := filepath.Join(dir, "main"), filepath.Join(dir, "feat-a"), filepath.Join(dir, "feat-b")

	if err := Step(ctx, "setup", dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"lib/user.sh": userSh, "bin/welcome.sh": welcomeSh, "check.sh": checkSh, ".crosscheck.toml": configToml,
	} {
		if got := read(t, filepath.Join(main, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if got := testutil.Git(t, main, "config", "user.email"); got != "demo@crosscheck.invalid" {
		t.Errorf("user.email = %q", got)
	}
	if got := testutil.Git(t, main, "branch", "--show-current"); got != "main" {
		t.Errorf("main worktree branch = %q", got)
	}
	for wt, branch := range map[string]string{a: "feat-a", b: "feat-b"} {
		if got := testutil.Git(t, wt, "branch", "--show-current"); got != branch {
			t.Errorf("%s branch = %q, want %s", wt, got, branch)
		}
	}
	checkPasses(t, main)

	if err := Step(ctx, "rename", dir); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(a, "lib/user.sh")); !strings.HasPrefix(got, "user_primary_email() {") {
		t.Errorf("rename left lib/user.sh as %q", got)
	}
	if got := strings.Split(read(t, filepath.Join(a, "bin/welcome.sh")), "\n")[3]; got != `email="$(user_primary_email)"` {
		t.Errorf("welcome.sh line 4 = %q", got)
	}
	if got := testutil.Git(t, a, "status", "--short"); got != "M bin/welcome.sh\n M lib/user.sh" {
		t.Errorf("feat-a status = %q", got)
	}

	if err := Step(ctx, "use-old", dir); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, b, "status", "--short"); got != "?? bin/invoice.sh" {
		t.Errorf("feat-b status = %q, want ?? bin/invoice.sh", got)
	}
	// Each agent's work passes on its own; only the merge breaks.
	checkPasses(t, a)
	checkPasses(t, b)

	if err := Step(ctx, "commit-a", dir); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, a, "log", "-1", "--format=%s"); got != "Rename user_email to user_primary_email" {
		t.Errorf("feat-a HEAD = %q", got)
	}
	if got := testutil.Git(t, a, "status", "--short"); got != "" {
		t.Errorf("feat-a not clean after commit-a: %q", got)
	}

	// Land feat-a the way crosscheck land would, then let B adapt.
	testutil.Git(t, main, "merge", "-q", "--no-ff", "--no-edit", "feat-a")
	if err := Step(ctx, "fix-b", dir); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, b, "log", "-2", "--format=%s"); got != "Use user_primary_email\nAdd invoice script" {
		t.Errorf("feat-b log = %q", got)
	}
	testutil.Git(t, b, "merge-base", "--is-ancestor", "main", "HEAD")
	if got := strings.Split(read(t, filepath.Join(b, "bin/invoice.sh")), "\n")[3]; got != `email="$(user_primary_email)"` {
		t.Errorf("invoice.sh line 4 = %q", got)
	}
	checkPasses(t, b)
}

func TestDemoStepErrors(t *testing.T) {
	ctx := context.Background()
	if err := Step(ctx, "dance", t.TempDir()); !errors.Is(err, ErrUnknownStep) {
		t.Fatalf("err = %v, want ErrUnknownStep", err)
	}
	dir := t.TempDir()
	if err := Setup(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if err := Setup(ctx, dir); err == nil {
		t.Fatal("a second setup in the same directory succeeded")
	}
	if err := Rename(ctx, t.TempDir()); err == nil {
		t.Fatal("rename without setup succeeded")
	}
}
