// Package e2e runs the SPEC §12.3 main flow against the built binary.
package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

// The test process gets testutil's git environment, and the binary
// inherits it.
func TestMain(m *testing.M) { testutil.Main(m) }

// flow runs crosscheck commands in the demo's main worktree.
type flow struct {
	t   *testing.T
	bin string
	dir string // the demo directory, $D in SPEC §12.3
}

// build compiles the binary into a temporary directory.
func build(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "crosscheck")
	cmd := exec.Command("go", "build", "-o", bin, "github.com/nahoomg/crosscheck/cmd/crosscheck") //nolint:noctx // a build, not a request
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

// run executes the binary in dir with stdin and returns its exit code and
// output.
func (f *flow) run(dir, stdin string, args ...string) (code int, stdout, stderr string) {
	f.t.Helper()
	cmd := exec.Command(f.bin, args...) //nolint:noctx // the binary under test
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		code = ee.ExitCode()
	default:
		f.t.Fatalf("running %v: %v", args, err)
	}
	return code, out.String(), errb.String()
}

// ok runs a command in the main worktree and fails the test unless it exits 0.
func (f *flow) ok(args ...string) string {
	f.t.Helper()
	code, out, errOut := f.run(filepath.Join(f.dir, "main"), "", args...)
	if code != 0 {
		f.t.Fatalf("crosscheck %s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), code, out, errOut)
	}
	return out
}

func (f *flow) state() state.State {
	f.t.Helper()
	var st state.State
	if err := json.Unmarshal([]byte(f.ok("status", "--json")), &st); err != nil {
		f.t.Fatal(err)
	}
	return st
}

// hook sends step 4's PostToolUse payload for feat-b and returns the
// delivered context, or "" when the hook printed nothing.
func (f *flow) hook() string {
	f.t.Helper()
	payload := fmt.Sprintf(`{"hook_event_name":"PostToolUse","cwd":"%s/feat-b","tool_name":"Edit","tool_input":{}}`, f.dir)
	code, out, errOut := f.run(filepath.Join(f.dir, "main"), payload, "hook", "post-tool-use")
	if code != 0 || errOut != "" {
		f.t.Fatalf("hook: exit %d, stderr %q", code, errOut)
	}
	if out == "" {
		return ""
	}
	var o struct {
		HookSpecificOutput struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out), &o); err != nil || o.HookSpecificOutput.HookEventName != "PostToolUse" {
		f.t.Fatalf("hook output %q: %v", out, err)
	}
	return o.HookSpecificOutput.AdditionalContext
}

func allClean(st state.State) bool {
	for _, c := range st.Cells {
		if c.Kind != state.KindClean {
			return false
		}
	}
	return len(st.Cells) == 3
}

func TestE2EMainFlow(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &flow{t: t, bin: build(t), dir: dir}
	if code, _, errOut := f.run(dir, "", "demo", "step", "setup", dir); code != 0 {
		t.Fatalf("setup: %s", errOut)
	}
	main := filepath.Join(dir, "main")

	// 1. Rows feat-a and feat-b, and every cell ✓.
	f.ok("watch", "--headless", "--once")
	text := f.ok("status")
	rows := strings.Split(strings.TrimSpace(text), "\n")
	if len(rows) != 4 || !strings.HasPrefix(rows[0], "crosscheck · base main@") || !strings.HasSuffix(rows[0], "all-in ✓") ||
		rows[2] != "feat-a   ✓ base   ✓" || rows[3] != "feat-b   ✓        ✓ base" {
		t.Fatalf("step 1 status:\n%s", text)
	}

	// 2. ?? bin/invoice.sh
	f.ok("demo", "step", "rename", dir)
	f.ok("demo", "step", "use-old", dir)
	if got := testutil.Git(t, filepath.Join(dir, "feat-b"), "status", "--short"); got != "?? bin/invoice.sh" {
		t.Fatalf("step 2: %q", got)
	}

	// 3. Exactly one failing cell, feat-a × feat-b, whose output contains user_email.
	f.ok("watch", "--headless", "--once")
	st := f.state()
	var failing []state.Cell
	for _, c := range st.Cells {
		if c.Kind == state.KindCheckFail {
			failing = append(failing, c)
		}
	}
	if len(failing) != 1 || failing[0].IsBase() || !strings.Contains(failing[0].OutputTail, "user_email") ||
		st.Label(failing[0].A)+" "+st.Label(failing[0].B) != "feat-a feat-b" {
		t.Fatalf("step 3 failing cells: %+v", failing)
	}

	// 4. A brief naming feat-a and quoting the user_email error; nothing the second time.
	brief := f.hook()
	if !strings.Contains(brief, "merged with branch feat-a") || !strings.Contains(brief, "user_email") {
		t.Fatalf("step 4 brief:\n%s", brief)
	}
	if again := f.hook(); again != "" {
		t.Fatalf("step 4, second call: %q", again)
	}

	// 5. The note, then "landed feat-a into main at" and a short SHA.
	f.ok("demo", "step", "commit-a", dir)
	out := f.ok("land", "feat-a")
	if !regexp.MustCompile(`^note: feat-b fails when merged with feat-a; it will need changes after this lands\nlanded feat-a into main at [0-9a-f]{7}\n$`).MatchString(out) {
		t.Fatalf("step 5 output %q", out)
	}

	// 6. feat-b's worktree id; step 4's hook now prints a brief saying main moved.
	f.ok("watch", "--headless", "--once")
	st = f.state()
	var baseFails []string
	for _, c := range st.Cells {
		if c.IsBase() && c.Kind == state.KindCheckFail {
			baseFails = append(baseFails, c.A)
		}
	}
	if len(baseFails) != 1 || st.Label(baseFails[0]) != "feat-b" {
		t.Fatalf("step 6 failing base cells: %v", baseFails)
	}
	if moved := f.hook(); !strings.Contains(moved, "now fails the project check when merged with main") || !strings.Contains(moved, "main moved from") {
		t.Fatalf("step 6 brief:\n%s", moved)
	}

	// 7. Every cell ✓.
	f.ok("demo", "step", "fix-b", dir)
	f.ok("watch", "--headless", "--once")
	if st := f.state(); !allClean(st) {
		t.Fatalf("step 7 cells: %+v", st.Cells)
	}

	// 8. "landed feat-b into main at" and a short SHA, then "all scripts ran".
	if out := f.ok("land", "feat-b"); !regexp.MustCompile(`^landed feat-b into main at [0-9a-f]{7}\n$`).MatchString(out) {
		t.Fatalf("step 8 output %q", out)
	}
	cmd := exec.Command("sh", "check.sh") //nolint:noctx // the demo's own check
	cmd.Dir = main
	if got, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(got)) != "all scripts ran" {
		t.Fatalf("step 8 check: %v %s", err, got)
	}

	// The binary's exit codes, which go run would hide.
	if code, _, _ := f.run(dir, "", "nope"); code != 2 {
		t.Fatalf("unknown command: exit %d, want 2", code)
	}
	if code, _, _ := f.run(t.TempDir(), "", "status"); code != 3 {
		t.Fatalf("outside a repository: exit %d, want 3", code)
	}
	if _, err := os.Stat(filepath.Join(main, ".git", "crosscheck", "state.json")); err != nil {
		t.Fatal(err)
	}
}
