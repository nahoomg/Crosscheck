package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

func TestMain(m *testing.M) { testutil.Main(m) }

// connect starts the server on in-memory transports and returns a client
// session to it.
func connect(t *testing.T, dir string) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	serverT, clientT := mcp.NewInMemoryTransports()
	ss, err := New(dir, "test").Connect(ctx, serverT, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		_ = ss.Wait()
	})
	return cs
}

// call invokes a tool and decodes its structured output into out.
func call(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any, out any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if out != nil && !res.IsError {
		b, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("structured output %s: %v", b, err)
		}
	}
	return res
}

func errorText(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, " ")
}

type fixture struct {
	repo    *testutil.Repo
	a, b, c string
	store   *state.Store
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	repo := testutil.NewRepo(t)
	f := &fixture{repo: repo, a: testutil.AddWorktree(t, repo, "feat-a"), b: testutil.AddWorktree(t, repo, "feat-b"), c: testutil.AddWorktree(t, repo, "feat-c")}
	r, err := gitx.Open(context.Background(), repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	f.store = state.NewStore(r.StateDir())
	return f
}

func id(path string) string { return gitx.WorktreeID(path) }

func (f *fixture) write(t *testing.T) {
	t.Helper()
	a, b, c := id(f.a), id(f.b), id(f.c)
	st := state.State{
		UpdatedAt: time.Date(2026, 12, 3, 10, 15, 4, 0, time.UTC),
		Base:      state.Base{Name: "main", SHA: "3f2a9c1e5b7d"},
		Worktrees: []state.Worktree{{ID: a, Path: f.a, Branch: "feat-a"}, {ID: b, Path: f.b, Branch: "feat-b"}, {ID: c, Path: f.c, Branch: "feat-c"}},
		AllIn:     state.AllIn{Members: []string{a, b, c}, Result: state.ResultFail, Summary: "sh check.sh exited 127"},
		Cells: []state.Cell{
			{A: a, B: state.BaseID, Kind: state.KindClean},
			{A: a, B: b, Kind: state.KindCheckFail, OutputTail: "user_email: not found\n"},
			{A: a, B: c, Kind: state.KindClean},
			{A: b, B: state.BaseID, Kind: state.KindClean},
			{A: b, B: c, Kind: state.KindTextConflict, Files: []string{"lib/user.sh"}},
			{A: c, B: state.BaseID, Kind: state.KindClean},
		},
		Briefs: []state.Brief{
			{Seq: 1, Worktree: b, CreatedAt: time.Date(2026, 12, 3, 10, 15, 3, 0, time.UTC), Text: "older"},
			{Seq: 2, Worktree: b, CreatedAt: time.Date(2026, 12, 3, 10, 15, 5, 0, time.UTC), Text: "Crosscheck: newest for feat-b"},
		},
	}
	if err := f.store.Write(st); err != nil {
		t.Fatal(err)
	}
}

func TestAC4_3_MCPStatusFiltersByWorktree(t *testing.T) {
	f := newFixture(t)
	f.write(t)
	cs := connect(t, f.repo.Dir)

	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"crosscheck_brief", "crosscheck_status"}) {
		t.Fatalf("tools %v", names)
	}

	var got StatusOutput
	call(t, cs, "crosscheck_status", map[string]any{"worktree": f.b + "/lib/user.sh"}, &got)
	var pairs []string
	for _, c := range got.Cells {
		if !c.Involves(id(f.b)) {
			t.Errorf("cell %s × %s doesn't involve feat-b", c.A, c.B)
		}
		pairs = append(pairs, c.A+"×"+c.B)
	}
	want := []string{id(f.a) + "×" + id(f.b), id(f.b) + "×" + state.BaseID, id(f.b) + "×" + id(f.c)}
	if !slices.Equal(pairs, want) {
		t.Fatalf("cells %v, want exactly feat-b's %v", pairs, want)
	}
	if got.Base.Name != "main" || got.AllIn.Result != state.ResultFail || got.UpdatedAt.IsZero() {
		t.Fatalf("status %+v", got)
	}

	var all StatusOutput
	call(t, cs, "crosscheck_status", map[string]any{}, &all)
	if len(all.Cells) != 6 {
		t.Fatalf("unfiltered status has %d cells, want 6", len(all.Cells))
	}

	var none StatusOutput
	call(t, cs, "crosscheck_status", map[string]any{"worktree": f.repo.Dir}, &none)
	if none.Cells == nil || len(none.Cells) != 0 {
		t.Fatalf("a path outside every agent got cells %v", none.Cells)
	}
	if res := call(t, cs, "crosscheck_status", map[string]any{"worktree": "relative/path"}, nil); !res.IsError {
		t.Fatal("a relative worktree path was accepted")
	}
}

func TestMCPBrief(t *testing.T) {
	f := newFixture(t)
	f.write(t)
	cs := connect(t, f.repo.Dir)
	var got BriefOutput
	call(t, cs, "crosscheck_brief", map[string]any{"worktree": f.b}, &got)
	if want := (BriefOutput{Found: true, Brief: "Crosscheck: newest for feat-b", CreatedAt: "2026-12-03T10:15:05Z"}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	var missing BriefOutput
	call(t, cs, "crosscheck_brief", map[string]any{"worktree": f.c}, &missing)
	if missing.Found {
		t.Fatalf("feat-c has no brief: %+v", missing)
	}
	if seq, err := f.store.ReadDelivered(id(f.b)); err != nil || seq != 0 {
		t.Fatalf("crosscheck_brief moved the delivered marker to %d (%v)", seq, err)
	}
}

func TestMCPWithoutState(t *testing.T) {
	f := newFixture(t)
	cs := connect(t, f.repo.Dir)
	res := call(t, cs, "crosscheck_status", map[string]any{}, nil)
	if !res.IsError || !strings.Contains(errorText(res), "no results yet") {
		t.Fatalf("result %+v", res)
	}
	res = call(t, connect(t, t.TempDir()), "crosscheck_status", map[string]any{}, nil)
	if !res.IsError || !strings.Contains(errorText(res), "not inside a git repository") {
		t.Fatalf("outside a repository: %q", errorText(res))
	}
}
