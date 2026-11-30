package cli

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nahoomg/crosscheck/internal/demo"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

func TestLandCommand(t *testing.T) {
	main := demoDir(t, "rename", "use-old")
	dir := filepath.Dir(main)
	if code, _, errOut := runIn(t, main, "watch", "--headless", "--once"); code != exitOK {
		t.Fatalf("watch: exit %d: %s", code, errOut)
	}
	// feat-a still has uncommitted changes.
	code, out, errOut := runIn(t, main, "land", "feat-a")
	if code != exitFailure || !strings.Contains(errOut, "uncommitted changes") || !strings.Contains(errOut, "  M lib/user.sh") {
		t.Fatalf("dirty land: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if err := demo.Step(context.Background(), "commit-a", dir); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runIn(t, main, "land", "--dry-run", "../feat-a")
	if code != exitOK || !strings.Contains(out, "would land feat-a into main at") {
		t.Fatalf("dry run: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	code, out, errOut = runIn(t, main, "land", "feat-a")
	if code != exitOK {
		t.Fatalf("land: exit %d: %s", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 || lines[0] != "note: feat-b fails when merged with feat-a; it will need changes after this lands" ||
		!regexp.MustCompile(`^landed feat-a into main at [0-9a-f]{7}$`).MatchString(lines[1]) {
		t.Fatalf("land output %q", out)
	}
	if got := testutil.Git(t, main, "log", "-1", "--format=%s"); got != "Merge branch 'feat-a' (crosscheck land)" {
		t.Fatalf("main HEAD %q", got)
	}
	if code, out, _ := runIn(t, main, "land", "feat-a"); code != exitOK || !strings.Contains(out, "already in main") {
		t.Fatalf("landing again: exit %d, %q", code, out)
	}
	if code, _, _ := runIn(t, main, "land"); code != exitUsage {
		t.Fatalf("no target: exit %d", code)
	}
	if code, _, errOut := runIn(t, main, "land", "nope"); code != exitFailure || !strings.Contains(errOut, `no branch or worktree named "nope"`) {
		t.Fatalf("unknown target: exit %d, %q", code, errOut)
	}
}
