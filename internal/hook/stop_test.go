package hook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

func stop(t *testing.T, input string, block bool) string {
	t.Helper()
	var out bytes.Buffer
	Stop(context.Background(), strings.NewReader(input), &out, block)
	return out.String()
}

func TestAC4_2_StopBlocksUnlessActive(t *testing.T) {
	f := newFixture(t)
	f.st.Cells = []state.Cell{
		{A: f.id(f.a), B: state.BaseID, Kind: state.KindClean},
		{A: f.id(f.b), B: state.BaseID, Kind: state.KindClean},
		{A: f.id(f.a), B: f.id(f.b), Kind: state.KindCheckFail},
	}
	f.save(t)

	out := stop(t, payloadFrom(t, "stop.json", f.b, ""), true)
	var got struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || strings.Count(out, "\n") != 1 {
		t.Fatalf("output %q isn't one JSON line: %v", out, err)
	}
	want := "Crosscheck: branch feat-b fails the project check when merged with branch feat-a. Details are available from: crosscheck brief --worktree " + f.b
	if got.Decision != "block" || got.Reason != want {
		t.Fatalf("got %+v\nwant reason %q", got, want)
	}
	if !strings.HasPrefix(out, `{"decision":"block","reason":`) {
		t.Fatalf("field order: %s", out)
	}

	if out := stop(t, payloadFrom(t, "stop_active.json", f.b, ""), true); out != "" {
		t.Fatalf("with stop_hook_active it printed %q", out)
	}
	if out := stop(t, payloadFrom(t, "stop.json", f.b, ""), false); out != "" {
		t.Fatalf("without --block it printed %q", out)
	}

	// A text conflict with base, and an agent with nothing failing.
	f.st.Cells[1].Kind = state.KindTextConflict
	f.st.Cells = append(f.st.Cells[:2], state.Cell{A: f.id(f.a), B: f.id(f.b), Kind: state.KindClean})
	f.save(t)
	out = stop(t, payloadFrom(t, "stop.json", f.b, ""), true)
	if !strings.Contains(out, "Crosscheck: branch feat-b has a text conflict with main. Details") {
		t.Fatalf("base conflict reason: %s", out)
	}
	if out := stop(t, payloadFrom(t, "stop.json", f.a, ""), true); out != "" {
		t.Fatalf("an agent without failing cells was blocked: %s", out)
	}
}

func TestHookNeverFailsOnGarbageInput(t *testing.T) {
	repo := testutil.NewRepo(t) // a repository without any Crosscheck state
	inputs := []string{
		"",
		"not json",
		"[1, 2, 3]",
		`{"cwd": 5}`,
		`{"cwd": "/nonexistent/path"}`,
		`{"cwd": "/"}`,
		`{"cwd": "` + repo.Dir + `", "tool_input": "a string"}`,
		`{"cwd": "` + repo.Dir + `", "tool_input": {"file_path": 7}}`,
		`{"cwd": "` + repo.Dir + `", "stop_hook_active": "yes"}`,
		strings.Repeat("{", 100000),
	}
	for _, in := range inputs {
		if out := postToolUse(t, in); out != "" {
			t.Errorf("post-tool-use on %.40q printed %q", in, out)
		}
		if out := stop(t, in, true); out != "" {
			t.Errorf("stop on %.40q printed %q", in, out)
		}
	}
	// A hook never creates Crosscheck's state directory.
	if _, err := os.Stat(repo.Dir + "/.git/crosscheck"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a hook created the state directory: %v", err)
	}

	// A corrupt state file is logged, not printed.
	f := newFixture(t)
	f.save(t)
	if err := os.WriteFile(f.store.Path(), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := postToolUse(t, payloadFrom(t, "post_tool_use_bash.json", f.b, "")); out != "" {
		t.Fatalf("printed %q for a corrupt state file", out)
	}
	logged, err := os.ReadFile(f.store.Dir() + "/crosscheck.log")
	if err != nil || !strings.Contains(string(logged), "post-tool-use") {
		t.Fatalf("log %q, %v", logged, err)
	}
}
