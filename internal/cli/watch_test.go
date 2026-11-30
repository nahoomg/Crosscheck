package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nahoomg/crosscheck/internal/demo"
	"github.com/nahoomg/crosscheck/internal/engine"
	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

func demoDir(t *testing.T, steps ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, step := range append([]string{"setup"}, steps...) {
		if err := demo.Step(context.Background(), step, dir); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "main")
}

func TestWatchOnceWritesState(t *testing.T) {
	main := demoDir(t, "rename", "use-old")
	code, out, errOut := runIn(t, main, "watch", "--headless", "--once")
	if code != exitOK || out != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	code, out, errOut = runIn(t, main, "status", "--json")
	if code != exitOK {
		t.Fatalf("status: exit %d: %s", code, errOut)
	}
	var st state.State
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatal(err)
	}
	if st.AllIn.Result != state.ResultFail || len(st.Worktrees) != 2 {
		t.Fatalf("all-in %+v with %d agents", st.AllIn, len(st.Worktrees))
	}
	if !strings.Contains(errOut, "warning: no crosscheck watch is running") {
		t.Fatalf("status stderr %q lacks the no-watch warning", errOut)
	}
}

func TestSecondWatchExits3(t *testing.T) {
	main := demoDir(t)
	r, err := gitx.Open(context.Background(), main)
	if err != nil {
		t.Fatal(err)
	}
	release, err := engine.LockWatch(r.StateDir())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	code, _, errOut := runIn(t, main, "watch", "--headless", "--once")
	if code != exitEnv || strings.TrimSpace(errOut) != "crosscheck watch is already running for this repository" {
		t.Fatalf("exit %d, stderr %q; want 3 and the running-watch message", code, errOut)
	}
	// While a watch holds the lock, status doesn't warn.
	writeState(t, main, state.State{Base: state.Base{Name: "main"}})
	if _, _, errOut := runIn(t, main, "status"); strings.Contains(errOut, "warning") {
		t.Fatalf("status warned while a watch runs: %q", errOut)
	}
}

func TestWatchNeedsConfig(t *testing.T) {
	repo := testutil.NewRepo(t)
	code, _, errOut := runIn(t, repo.Dir, "watch", "--once")
	if code != exitUsage || !strings.Contains(errOut, "no .crosscheck.toml") || !strings.Contains(errOut, "crosscheck init") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	testutil.WriteFile(t, repo.Dir, ".crosscheck.toml", "check = \"true\"\ndebounce = \"soon\"\n")
	code, _, errOut = runIn(t, repo.Dir, "watch", "--once")
	if code != exitUsage || !strings.Contains(errOut, "debounce: expected a duration") {
		t.Fatalf("invalid config: exit %d, stderr %q", code, errOut)
	}
}

func TestHeadlessLine(t *testing.T) {
	got := headlessLine(matrixState())
	want := "base main@3f2a9c1 · 3 agents · all-in ✗ · failing: feat-a × feat-b (check), feat-b × feat-c (text)"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
