package hook

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

func TestMain(m *testing.M) { testutil.Main(m) }

// fixture is a repository with agents feat-a and feat-b and a state file.
type fixture struct {
	repo  *testutil.Repo
	a, b  string // worktree paths
	store *state.Store
	st    state.State
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	repo := testutil.NewRepo(t)
	f := &fixture{repo: repo, a: testutil.AddWorktree(t, repo, "feat-a"), b: testutil.AddWorktree(t, repo, "feat-b")}
	r, err := gitx.Open(context.Background(), repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	f.store = state.NewStore(r.StateDir())
	f.st = state.State{
		Base: state.Base{Name: "main"},
		Worktrees: []state.Worktree{
			{ID: gitx.WorktreeID(f.a), Path: f.a, Branch: "feat-a"},
			{ID: gitx.WorktreeID(f.b), Path: f.b, Branch: "feat-b"},
		},
	}
	return f
}

func (f *fixture) id(path string) string { return gitx.WorktreeID(path) }

func (f *fixture) addBrief(path, text string) {
	f.st.AddBrief(state.Brief{Seq: f.st.MaxSeq() + 1, Worktree: f.id(path), CreatedAt: time.Now().UTC(), Text: text})
}

func (f *fixture) save(t *testing.T) {
	t.Helper()
	if err := f.store.Write(f.st); err != nil {
		t.Fatal(err)
	}
}

// payloadFrom fills a testdata fixture's placeholders.
func payloadFrom(t *testing.T, name, cwd, file string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer("{{CWD}}", cwd, "{{FILE}}", file).Replace(string(b))
}

func postToolUse(t *testing.T, input string) string {
	t.Helper()
	var out bytes.Buffer
	PostToolUse(context.Background(), strings.NewReader(input), &out)
	return out.String()
}

// context returns the additionalContext of a PostToolUse output line.
func additionalContext(t *testing.T, out string) string {
	t.Helper()
	if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
		t.Fatalf("output %q isn't one line", out)
	}
	var o struct {
		HookSpecificOutput struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out), &o); err != nil {
		t.Fatalf("output isn't JSON: %v\n%s", err, out)
	}
	if o.HookSpecificOutput.HookEventName != "PostToolUse" {
		t.Fatalf("hookEventName = %q", o.HookSpecificOutput.HookEventName)
	}
	return o.HookSpecificOutput.AdditionalContext
}

func TestAC4_1_PostToolUseDeliversOnce(t *testing.T) {
	f := newFixture(t)
	f.addBrief(f.b, "Crosscheck: branch feat-b fails the project check when merged with branch feat-a.")
	f.save(t)

	in := payloadFrom(t, "post_tool_use_bash.json", f.b, "")
	got := additionalContext(t, postToolUse(t, in))
	if got != "Crosscheck: branch feat-b fails the project check when merged with branch feat-a." {
		t.Fatalf("additionalContext = %q", got)
	}
	if out := postToolUse(t, in); out != "" {
		t.Fatalf("second identical call printed %q, want nothing", out)
	}
	if seq, err := f.store.ReadDelivered(f.id(f.b)); err != nil || seq != 1 {
		t.Fatalf("delivered marker = %d, %v", seq, err)
	}

	// A new brief is delivered on the next call.
	f.addBrief(f.b, "second brief")
	f.save(t)
	if got := additionalContext(t, postToolUse(t, in)); got != "second brief" {
		t.Fatalf("next delivery %q", got)
	}
}

func TestHookResolvesTheAgentByFilePath(t *testing.T) {
	f := newFixture(t)
	f.addBrief(f.a, "for feat-a")
	f.addBrief(f.b, "for feat-b")
	f.save(t)
	// cwd is in the main worktree, which is no agent; the edited file is in feat-a.
	in := payloadFrom(t, "post_tool_use_edit.json", f.repo.Dir, filepath.Join(f.a, "lib", "user.sh"))
	if got := additionalContext(t, postToolUse(t, in)); got != "for feat-a" {
		t.Fatalf("delivered %q, want feat-a's brief", got)
	}
	// A relative file_path resolves against cwd.
	rel := payloadFrom(t, "post_tool_use_edit.json", f.b, "bin/invoice.sh")
	if got := additionalContext(t, postToolUse(t, rel)); got != "for feat-b" {
		t.Fatalf("delivered %q, want feat-b's brief", got)
	}
	// Outside every agent: nothing.
	if out := postToolUse(t, payloadFrom(t, "post_tool_use_bash.json", f.repo.Dir, "")); out != "" {
		t.Fatalf("main worktree got %q", out)
	}
}

func TestHookDeliversAtMostThreeBriefs(t *testing.T) {
	f := newFixture(t)
	for i := 1; i <= 5; i++ {
		f.addBrief(f.b, "brief "+string(rune('0'+i)))
	}
	f.addBrief(f.a, "not for feat-b")
	f.save(t)
	got := additionalContext(t, postToolUse(t, payloadFrom(t, "post_tool_use_bash.json", f.b, "")))
	if got != "brief 3\n\nbrief 4\n\nbrief 5" {
		t.Fatalf("delivered %q, want the 3 newest, oldest first", got)
	}
	if seq, _ := f.store.ReadDelivered(f.id(f.b)); seq != 5 {
		t.Fatalf("marker = %d, want 5", seq)
	}
	if out := postToolUse(t, payloadFrom(t, "post_tool_use_bash.json", f.b, "")); out != "" {
		t.Fatalf("skipped briefs were delivered later: %q", out)
	}
}

func TestHookOutputIsSanitized(t *testing.T) {
	f := newFixture(t)
	f.addBrief(f.b, "\x1b[31mred\x1b[0m and <tags> & \x07bell")
	f.save(t)
	out := postToolUse(t, payloadFrom(t, "post_tool_use_bash.json", f.b, ""))
	if strings.Contains(out, `\u001b`) || strings.Contains(out, `\u0007`) || !strings.Contains(out, "<tags> &") {
		t.Fatalf("output %q", out)
	}
	if got := additionalContext(t, out); got != "red and <tags> & bell" {
		t.Fatalf("additionalContext %q", got)
	}
}
