package tui

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

func TestMain(m *testing.M) { testutil.Main(m) }

var t0 = time.Date(2026, 12, 3, 10, 15, 0, 0, time.UTC)

// plain is a 100×30 dashboard rendered without ANSI, as golden files need.
func plain() ui {
	return ui{width: 100, height: 30, haveState: true, details: true, canLand: true, now: t0.Add(4 * time.Second)}
}

// specState is the example in SPEC §4.5.
func specState() state.State {
	a, b, c := "aaaaaaaa", "bbbbbbbb", "cccccccc"
	return state.State{
		Version: state.Version, UpdatedAt: t0,
		Base: state.Base{Name: "main", SHA: "3f2a9c1e5b7d0000000000000000000000000000"},
		Worktrees: []state.Worktree{
			{ID: a, Path: "/w/feat-a", Branch: "feat-a", Snapshot: "s1"},
			{ID: b, Path: "/w/feat-b", Branch: "feat-b", Snapshot: "s2"},
			{ID: c, Path: "/w/feat-c", Branch: "feat-c", Snapshot: "s3", Behind: true},
		},
		AllIn: state.AllIn{Result: state.ResultFail},
		Cells: []state.Cell{
			{A: a, B: state.BaseID, Kind: state.KindClean, Files: []string{"lib/user.sh", "bin/welcome.sh"}, Summary: "sh check.sh passed", UpdatedAt: t0},
			{
				A: a, B: b, Kind: state.KindCheckFail, Summary: "sh check.sh exited 127",
				OutputTail: "bin/invoice.sh: 4: user_email: not found\n", UpdatedAt: t0,
			},
			{A: a, B: c, Kind: state.KindClean, UpdatedAt: t0},
			{A: b, B: state.BaseID, Kind: state.KindClean, Files: []string{"bin/invoice.sh"}, UpdatedAt: t0},
			{A: b, B: c, Kind: state.KindTextConflict, Files: []string{"lib/user.sh"}, Summary: "text conflict in lib/user.sh", UpdatedAt: t0},
			{A: c, B: state.BaseID, Kind: state.KindClean, UpdatedAt: t0},
		},
	}
}

// kindsState has a cell of every remaining kind.
func kindsState() state.State {
	a, b, c := "11111111", "22222222", "33333333"
	return state.State{
		Base: state.Base{Name: "trunk", SHA: "8d41e02aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		Worktrees: []state.Worktree{
			{ID: a, Branch: "checking", Snapshot: "s"},
			{ID: b, Branch: "stale", Snapshot: "s"},
			{ID: c, Head: "0123456789abcdef", Snapshot: "s"},
		},
		AllIn: state.AllIn{Result: state.ResultChecking},
		Cells: []state.Cell{
			{A: a, B: state.BaseID, Kind: state.KindChecking},
			{A: a, B: b, Kind: state.KindStale, Summary: "make test exited 2", UpdatedAt: t0},
			{A: a, B: c, Kind: state.KindChecking},
			{A: b, B: state.BaseID, Kind: state.KindClean, Flaky: true, Summary: "make test passed", UpdatedAt: t0},
			{A: b, B: c, Kind: state.KindUnknown, Summary: "fails only when 3 or more branches are merged"},
			{A: c, B: state.BaseID, Kind: state.KindTextConflict, Files: []string{"go.mod"}, Summary: "text conflict in go.mod", UpdatedAt: t0},
		},
	}
}

func TestAC5_1_EmptyState(t *testing.T) {
	got := render(state.State{Base: state.Base{Name: "main", SHA: "abc1234"}}, plain())
	if !strings.Contains(got, "\n"+noAgents+"\n") {
		t.Fatalf("empty dashboard lacks %q:\n%s", noAgents, got)
	}
	if noAgents != "No agent worktrees yet. Create one with: git worktree add ../feat-x -b feat-x" {
		t.Fatal("the message differs from AC5.1")
	}
}

func TestMatrixGolden(t *testing.T) {
	spec := plain()
	spec.col = 1 // feat-a × feat-b
	testutil.Golden(t, "matrix_spec.golden", render(specState(), spec))

	kinds := plain()
	kinds.row, kinds.col = 1, 1 // the flaky base cell
	testutil.Golden(t, "matrix_kinds.golden", render(kindsState(), kinds))

	testutil.Golden(t, "loading.golden", render(state.State{}, ui{width: 100, height: 30}))

	help := plain()
	help.help, help.canLand = true, true
	testutil.Golden(t, "help.golden", render(specState(), help))

	errs := plain()
	errs.row, errs.col, errs.narration = 1, 2, "Merged, they fail. feat-b gets this brief on its next tool call."
	withErrors := specState()
	withErrors.Errors = []state.Error{{At: t0, Message: "older problem"}, {At: t0, Message: "feat-d: worktree vanished"}}
	testutil.Golden(t, "errors_narration.golden", render(withErrors, errs))

	brief := plain()
	brief.row, brief.col, brief.brief = 1, 0, true
	withBrief := specState()
	withBrief.Briefs = []state.Brief{{Seq: 1, Worktree: "bbbbbbbb", Text: "Crosscheck: branch feat-b fails the project check when merged with branch feat-a.\nThis message comes from the Crosscheck tool watching this repository."}}
	testutil.Golden(t, "brief.golden", render(withBrief, brief))
}

func TestRenderFitsTheScreen(t *testing.T) {
	st := specState()
	for _, size := range [][2]int{{100, 30}, {60, 12}, {40, 8}} {
		u := plain()
		u.width, u.height = size[0], size[1]
		lines := strings.Split(render(st, u), "\n")
		if len(lines) != size[1] {
			t.Errorf("%dx%d: %d lines", size[0], size[1], len(lines))
		}
		for _, l := range lines {
			if w := lipglossWidth(l); w > size[0] {
				t.Errorf("%dx%d: line %q is %d wide", size[0], size[1], l, w)
			}
		}
	}
}

func TestStyledRenderUsesColorUnlessNoColor(t *testing.T) {
	u := plain()
	u.styled, u.color = true, true
	colored := render(specState(), u)
	if !strings.Contains(colored, "\x1b[") {
		t.Fatal("styled render has no ANSI styling")
	}
	u.color = false // NO_COLOR
	noColor := render(specState(), u)
	if strings.Contains(noColor, "\x1b[3") || strings.Contains(noColor, "\x1b[9") || strings.Contains(noColor, "38;") {
		t.Fatalf("NO_COLOR render still sets colours: %q", noColor)
	}
	if !strings.Contains(noColor, "\x1b[7m") {
		t.Fatal("the selection isn't shown without colour")
	}
}

func lipglossWidth(s string) int { return lipgloss.Width(s) }
