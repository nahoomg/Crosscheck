package gitx_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nahoomg/crosscheck/internal/gitx"
)

// fakeGit puts a git that prints version on PATH, or no git when version is
// empty.
func fakeGit(t *testing.T, version string) {
	t.Helper()
	dir := t.TempDir()
	if version != "" {
		script := "#!/bin/sh\necho 'git version " + version + "'\n"
		if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o700); err != nil { //nolint:gosec // an executable test script
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

func TestAC1_5_OpenRejectsOldGit(t *testing.T) {
	fakeGit(t, "2.30.0")
	_, err := gitx.Open(context.Background(), t.TempDir())
	if !errors.Is(err, gitx.ErrGitTooOld) {
		t.Fatalf("err = %v, want ErrGitTooOld", err)
	}
	if want := "crosscheck needs git 2.38 or later (found 2.30.0)"; err.Error() != want {
		t.Fatalf("message = %q, want %q", err, want)
	}
}

func TestOpenWithoutGit(t *testing.T) {
	fakeGit(t, "")
	_, err := gitx.Open(context.Background(), t.TempDir())
	if !errors.Is(err, gitx.ErrGitTooOld) || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("err = %v, want ErrGitTooOld naming the missing git", err)
	}
}

func TestParseVersion(t *testing.T) {
	for in, want := range map[string]string{
		"git version 2.43.0":                  "2.43.0",
		"git version 2.39.3 (Apple Git-146)":  "2.39.3",
		"git version 2.45.1.windows.1":        "2.45.1",
		"git version 2.38":                    "2.38",
		"git version 3.0.0-rc1 (experiments)": "3.0.0",
	} {
		_, _, got, ok := gitx.ParseVersion(in)
		if !ok || got != want {
			t.Errorf("ParseVersion(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if _, _, _, ok := gitx.ParseVersion("no digits"); ok {
		t.Error("ParseVersion accepted garbage")
	}
}

func TestOpenNotARepo(t *testing.T) {
	_, err := gitx.Open(context.Background(), t.TempDir())
	if !errors.Is(err, gitx.ErrNotARepo) {
		t.Fatalf("err = %v, want ErrNotARepo", err)
	}
}

func TestErrorCarriesSubcommandAndStderr(t *testing.T) {
	_, err := gitx.Command(context.Background(), t.TempDir(), nil, "rev-parse", "--verify", "nope")
	var ge *gitx.Error
	if !errors.As(err, &ge) || ge.ExitCode <= 0 {
		t.Fatalf("err = %v, want a *gitx.Error with an exit code", err)
	}
	if !strings.HasPrefix(err.Error(), "git rev-parse: ") || !strings.Contains(err.Error(), "fatal") {
		t.Fatalf("message = %q", err)
	}
}

func TestCommandSetsSafeEnvironment(t *testing.T) {
	t.Setenv("GIT_INDEX_FILE", "/nonexistent/index")
	dir := t.TempDir()
	if _, err := gitx.Command(context.Background(), dir, nil, "init", "-q"); err != nil {
		t.Fatal(err)
	}
	env, err := gitx.Command(context.Background(), dir, nil, "-c", "alias.env=!env", "env")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"GIT_OPTIONAL_LOCKS=0", "LC_ALL=C", "GIT_TERMINAL_PROMPT=0"} {
		if !strings.Contains(env, want+"\n") {
			t.Errorf("git environment lacks %s", want)
		}
	}
	if strings.Contains(env, "GIT_INDEX_FILE=/nonexistent") {
		t.Error("inherited GIT_INDEX_FILE reached git")
	}
}
