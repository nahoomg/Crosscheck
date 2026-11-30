package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

var devBuild = BuildInfo{Version: "dev", Commit: "none", Date: "unknown"}

// run invokes Run with captured output.
func run(t *testing.T, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = Run(context.Background(), args, IO{In: strings.NewReader(stdin), Out: &out, Err: &errb}, devBuild)
	return code, out.String(), errb.String()
}

func TestVersionOutput(t *testing.T) {
	code, out, errOut := run(t, "", "version")
	if code != exitOK {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, errOut)
	}
	if want := "crosscheck dev (commit none, built unknown)\n"; out != want {
		t.Fatalf("stdout = %q, want %q", out, want)
	}
}

func TestUnknownCommandExits2(t *testing.T) {
	code, out, errOut := run(t, "", "nope")
	if code != exitUsage {
		t.Fatalf("exit = %d, want 2", code)
	}
	if out != "" {
		t.Fatalf("stdout = %q, want nothing", out)
	}
	if !strings.Contains(errOut, `unknown command "nope"`) || !strings.Contains(errOut, "Usage:") {
		t.Fatalf("stderr = %q, want the unknown command and usage", errOut)
	}
}

func TestNoArgumentsPrintsUsage(t *testing.T) {
	code, _, errOut := run(t, "")
	if code != exitUsage || !strings.Contains(errOut, "Usage:") {
		t.Fatalf("exit = %d, stderr = %q; want 2 and usage", code, errOut)
	}
}

func TestParseArgsInterspersed(t *testing.T) {
	e := &env{io: IO{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}}}
	fs := newFlagSet(e, "x", "x")
	dry := fs.Bool("dry-run", false, "")
	pos, err := parseArgs(fs, []string{"feat-a", "--dry-run", "--", "-weird"})
	if err != nil {
		t.Fatal(err)
	}
	if !*dry || len(pos) != 2 || pos[0] != "feat-a" || pos[1] != "-weird" {
		t.Fatalf("dry=%v pos=%q", *dry, pos)
	}
}
