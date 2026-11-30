package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDemoStepCommand(t *testing.T) {
	dir := t.TempDir()
	if code, _, errOut := runIn(t, "", "demo", "step", "setup", dir); code != exitOK {
		t.Fatalf("demo step setup: exit %d: %s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "main", "check.sh")); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runIn(t, "", "demo", "step", "dance", dir); code != exitUsage || !strings.Contains(errOut, "unknown demo step") {
		t.Fatalf("unknown step: exit %d, %q", code, errOut)
	}
	if code, _, _ := runIn(t, "", "demo", "step", "setup"); code != exitUsage {
		t.Fatalf("missing dir: exit %d", code)
	}
	if code, _, errOut := runIn(t, "", "demo", "step", "setup", dir); code != exitFailure || errOut == "" {
		t.Fatalf("setup twice: exit %d, %q", code, errOut)
	}
	_, _, usage := runIn(t, "", "nope")
	if strings.Contains(usage, "demo") {
		t.Fatalf("usage lists the hidden demo command:\n%s", usage)
	}
}
