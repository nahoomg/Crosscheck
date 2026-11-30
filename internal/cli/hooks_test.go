package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nahoomg/crosscheck/internal/testutil"
)

// settingsJSON extracts and parses the settings.json snippet.
func settingsJSON(t *testing.T, out string) map[string]map[string][]map[string]any {
	t.Helper()
	start := strings.Index(out, "{\n")
	end := strings.Index(out, "\n}\n") + 2
	var v map[string]map[string][]map[string]any
	if err := json.Unmarshal([]byte(out[start:end]), &v); err != nil {
		t.Fatalf("settings snippet isn't JSON: %v\n%s", err, out[start:end])
	}
	return v
}

func TestHooksPrint(t *testing.T) {
	code, out, _ := runIn(t, t.TempDir(), "hooks", "print")
	if code != exitOK {
		t.Fatalf("exit %d", code)
	}
	hooks := settingsJSON(t, out)["hooks"]
	if len(hooks["PostToolUse"]) != 1 || hooks["Stop"] != nil {
		t.Fatalf("hooks without --block: %v", hooks)
	}
	for _, want := range []string{
		`"command": "crosscheck hook post-tool-use", "timeout": 10`,
		"claude mcp add crosscheck -- crosscheck mcp",
		"`crosscheck status --json --worktree \"$PWD\"`",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	testutil.Golden(t, "hooks_print.golden", out)

	code, out, _ = runIn(t, t.TempDir(), "hooks", "print", "--block")
	if code != exitOK {
		t.Fatalf("--block: exit %d", code)
	}
	hooks = settingsJSON(t, out)["hooks"]
	if len(hooks["PostToolUse"]) != 1 || len(hooks["Stop"]) != 1 || !strings.Contains(out, `"crosscheck hook stop --block"`) {
		t.Fatalf("hooks with --block: %v", hooks)
	}
	testutil.Golden(t, "hooks_print_block.golden", out)

	if code, _, _ := runIn(t, t.TempDir(), "hooks"); code != exitUsage {
		t.Fatalf("hooks without print: exit %d", code)
	}
}
