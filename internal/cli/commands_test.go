package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nahoomg/crosscheck/internal/config"
	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

func TestMain(m *testing.M) { testutil.Main(m) }

// runIn invokes the CLI as if started in dir.
func runIn(t *testing.T, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = runAt(context.Background(), dir, args, IO{In: strings.NewReader(""), Out: &out, Err: &errb}, devBuild)
	return code, out.String(), errb.String()
}

func TestInitDetectsGoAndRefusesOverwrite(t *testing.T) {
	repo := testutil.NewRepo(t)
	testutil.WriteFile(t, repo.Dir, "go.mod", "module x\n")
	code, out, errOut := runIn(t, repo.Dir, "init")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if lines[0] != "wrote .crosscheck.toml (detected: go)" || len(lines) != 2 ||
		!strings.HasPrefix(lines[1], "next:") || !strings.Contains(lines[1], "crosscheck watch") || !strings.Contains(lines[1], "crosscheck hooks print") {
		t.Fatalf("output = %q", out)
	}
	path := filepath.Join(repo.Dir, config.FileName)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Base != "main" || cfg.Check != "go build ./... && go vet ./... && go test -short ./..." {
		t.Fatalf("written config %+v", cfg)
	}

	if code, _, errOut := runIn(t, repo.Dir, "init"); code != exitFailure || !strings.Contains(errOut, "already exists") {
		t.Fatalf("second init: exit %d, stderr %q", code, errOut)
	}
	if err := os.WriteFile(path, []byte("check = \"x\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runIn(t, repo.Dir, "init", "--force"); code != exitOK {
		t.Fatalf("init --force: exit %d: %s", code, errOut)
	}
	if cfg, err := config.Load(path); err != nil || cfg.Check == "x" {
		t.Fatalf("--force didn't rewrite the file: %+v, %v", cfg, err)
	}
}

func TestInitWarnsWhenNothingDetected(t *testing.T) {
	repo := testutil.NewRepo(t)
	code, out, errOut := runIn(t, repo.Dir, "init")
	if code != exitOK || !strings.HasPrefix(out, "wrote .crosscheck.toml (detected: nothing)") {
		t.Fatalf("exit %d, stdout %q", code, out)
	}
	if !strings.Contains(errOut, "warning:") || !strings.Contains(errOut, "make test") {
		t.Fatalf("stderr = %q, want a warning about make test", errOut)
	}
}

func TestOutsideRepoExits3(t *testing.T) {
	for _, args := range [][]string{{"init"}, {"status"}, {"brief", "--worktree", "."}} {
		code, _, errOut := runIn(t, t.TempDir(), args...)
		if code != exitEnv || !strings.Contains(errOut, "not inside a git repository") {
			t.Errorf("%v: exit %d, stderr %q; want 3", args, code, errOut)
		}
	}
}

func TestConfigErrorExits2(t *testing.T) {
	_, err := config.Parse([]byte("check = \"x\"\ndebounce = \"soon\""))
	var errb bytes.Buffer
	e := &env{io: IO{Out: &bytes.Buffer{}, Err: &errb}}
	if code := e.fail(err); code != exitUsage {
		t.Fatalf("exit %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "debounce: expected a duration") {
		t.Fatalf("stderr %q doesn't name the field", errb.String())
	}
}

var t0 = time.Date(2026, 12, 3, 10, 15, 4, 0, time.UTC)

// matrixState is the dashboard example from SPEC §4.5.
func matrixState() state.State {
	return state.State{
		Version: state.Version, UpdatedAt: t0,
		Base: state.Base{Name: "main", SHA: "3f2a9c1e5b7d0000000000000000000000000000"},
		Worktrees: []state.Worktree{
			{ID: "aaaaaaaa", Path: "/home/me/app-feat-a", Branch: "feat-a"},
			{ID: "bbbbbbbb", Path: "/home/me/app-feat-b", Branch: "feat-b"},
			{ID: "cccccccc", Path: "/home/me/app-feat-c", Branch: "feat-c", Behind: true},
		},
		AllIn: state.AllIn{Result: state.ResultFail, Summary: "sh check.sh exited 127"},
		Cells: []state.Cell{
			{A: "aaaaaaaa", B: state.BaseID, Kind: state.KindClean, Summary: "sh check.sh passed"},
			{A: "bbbbbbbb", B: state.BaseID, Kind: state.KindClean, Summary: "sh check.sh passed"},
			{A: "cccccccc", B: state.BaseID, Kind: state.KindClean, Summary: "sh check.sh passed"},
			{
				A: "aaaaaaaa", B: "bbbbbbbb", Kind: state.KindCheckFail, Summary: "sh check.sh exited 127",
				OutputTail: "\x1b[31mbin/invoice.sh: 4: user_email: not found\x1b[0m\n",
			},
			{A: "aaaaaaaa", B: "cccccccc", Kind: state.KindClean, Summary: "sh check.sh passed"},
			{A: "bbbbbbbb", B: "cccccccc", Kind: state.KindTextConflict, Files: []string{"lib/user.sh"}, Summary: "text conflict in lib/user.sh"},
		},
		Errors: []state.Error{{At: t0, Message: "older error"}, {At: t0, Message: "worktree /home/me/app-feat-d disappeared"}},
	}
}

// kindsState has every other kind of cell, a detached agent and no errors.
func kindsState() state.State {
	return state.State{
		Version: state.Version,
		Base:    state.Base{Name: "trunk", SHA: "8d41e02aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		Worktrees: []state.Worktree{
			{ID: "11111111", Path: "/w/one", Branch: "one"},
			{ID: "22222222", Path: "/w/two", Head: "0123456789abcdef"},
		},
		AllIn: state.AllIn{Result: state.ResultChecking},
		Cells: []state.Cell{
			{A: "11111111", B: state.BaseID, Kind: state.KindClean, Flaky: true, Summary: "make test passed"},
			{A: "22222222", B: state.BaseID, Kind: state.KindCheckFail, Summary: "make test timed out after 5m0s"},
			{A: "11111111", B: "22222222", Kind: state.KindStale},
		},
	}
}

func TestStatusGoldenText(t *testing.T) {
	testutil.Golden(t, "status_matrix.golden", renderStatus(matrixState()))
	testutil.Golden(t, "status_kinds.golden", renderStatus(kindsState()))
	testutil.Golden(t, "status_empty.golden", renderStatus(state.State{Base: state.Base{Name: "main"}}))
	st := matrixState()
	st.Cells = st.CellsFor("bbbbbbbb")
	w, _ := st.Worktree("bbbbbbbb")
	testutil.Golden(t, "status_worktree.golden", renderWorktreeStatus(st, w))
}

// writeState stores st as the repository's state file.
func writeState(t *testing.T, dir string, st state.State) {
	t.Helper()
	r, err := gitx.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := state.NewStore(r.StateDir()).Write(st); err != nil {
		t.Fatal(err)
	}
}

func TestStatusCommand(t *testing.T) {
	repo := testutil.NewRepo(t)
	if code, _, errOut := runIn(t, repo.Dir, "status"); code != exitFailure || !strings.Contains(errOut, "no results yet") {
		t.Fatalf("before any watch: exit %d, stderr %q", code, errOut)
	}
	st := matrixState()
	st.Worktrees[1].Path = filepath.Join(repo.Root, "feat-b")
	st.AddBrief(state.Brief{Seq: 1, Worktree: "aaaaaaaa", Text: "for a"})
	st.AddBrief(state.Brief{Seq: 2, Worktree: "bbbbbbbb", Text: "for b"})
	writeState(t, repo.Dir, st)

	code, out, errOut := runIn(t, repo.Dir, "status")
	if code != exitOK || out != renderStatus(st) {
		t.Fatalf("exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}

	code, out, _ = runIn(t, repo.Dir, "status", "--json", "--worktree", filepath.Join(repo.Root, "feat-b", "lib"))
	if code != exitOK {
		t.Fatalf("status --json --worktree: exit %d", code)
	}
	var got state.State
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if len(got.Cells) != 3 || len(got.Briefs) != 1 || got.Briefs[0].Text != "for b" || len(got.Worktrees) != 3 {
		t.Fatalf("filtered state: %d cells, briefs %+v", len(got.Cells), got.Briefs)
	}
	for _, c := range got.Cells {
		if !c.Involves("bbbbbbbb") {
			t.Errorf("cell %s × %s doesn't involve feat-b", c.A, c.B)
		}
	}

	if code, out, _ := runIn(t, repo.Dir, "status", "--worktree", "../feat-b"); code != exitOK || !strings.HasPrefix(out, "feat-b (worktree ") {
		t.Fatalf("status --worktree text: exit %d, %q", code, out)
	}
	if code, _, errOut := runIn(t, repo.Dir, "status", "--worktree", "/elsewhere"); code != exitFailure || !strings.Contains(errOut, "isn't an agent worktree") {
		t.Fatalf("unknown worktree: exit %d, %q", code, errOut)
	}
}

func TestStatusRejectsUnknownVersion(t *testing.T) {
	repo := testutil.NewRepo(t)
	r, err := gitx.Open(context.Background(), repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := state.EnsureDir(r.StateDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.StateDir(), "state.json"), []byte(`{"version": 9}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runIn(t, repo.Dir, "status"); code != exitEnv || !strings.Contains(errOut, "version 9") {
		t.Fatalf("exit %d, stderr %q; want 3", code, errOut)
	}
}

func TestBriefCommand(t *testing.T) {
	repo := testutil.NewRepo(t)
	wt := filepath.Join(repo.Root, "feat-b")
	if code, out, _ := runIn(t, repo.Dir, "brief", "--worktree", wt, "--json"); code != exitOK || out != "{\"found\":false,\"brief\":\"\",\"created_at\":\"\"}\n" {
		t.Fatalf("no state: exit %d, %q", code, out)
	}
	st := matrixState()
	st.Worktrees[1].Path = wt
	st.AddBrief(state.Brief{Seq: 4, Worktree: "bbbbbbbb", CreatedAt: t0, Text: "older"})
	st.AddBrief(state.Brief{Seq: 9, Worktree: "bbbbbbbb", CreatedAt: t0.Add(time.Minute), Text: "Crosscheck: newest"})
	writeState(t, repo.Dir, st)

	code, out, _ := runIn(t, repo.Dir, "brief", "--json", "--worktree", wt)
	var got briefJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != exitOK {
		t.Fatalf("exit %d, %v: %q", code, err, out)
	}
	if want := (briefJSON{Found: true, Brief: "Crosscheck: newest", CreatedAt: "2026-12-03T10:16:04Z"}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if code, out, _ := runIn(t, repo.Dir, "brief", "--worktree", wt); code != exitOK || out != "Crosscheck: newest\n" {
		t.Fatalf("text: exit %d, %q", code, out)
	}
	if code, _, errOut := runIn(t, repo.Dir, "brief", "--worktree", "/home/me/app-feat-c"); code != exitFailure || !strings.Contains(errOut, "no brief") {
		t.Fatalf("no brief: exit %d, %q", code, errOut)
	}
	if code, _, _ := runIn(t, repo.Dir, "brief"); code != exitUsage {
		t.Fatalf("missing --worktree: exit %d, want 2", code)
	}
	// Reading a brief never moves the hook's delivered marker.
	r, _ := gitx.Open(context.Background(), repo.Dir)
	if seq, err := state.NewStore(r.StateDir()).ReadDelivered("bbbbbbbb"); err != nil || seq != 0 {
		t.Fatalf("delivered marker = %d, %v", seq, err)
	}
}
