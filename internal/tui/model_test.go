package tui

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nahoomg/crosscheck/internal/state"
)

// fakeEngine feeds states to the dashboard and records rechecks.
type fakeEngine struct {
	updates  chan state.State
	mu       sync.Mutex
	rechecks [][]string
	landed   []string
}

func newFakeEngine() *fakeEngine { return &fakeEngine{updates: make(chan state.State, 1)} }

func (f *fakeEngine) Subscribe() <-chan state.State { return f.updates }

func (f *fakeEngine) Recheck(ids ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rechecks = append(f.rechecks, ids)
}

func (f *fakeEngine) Land(_ context.Context, path string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.landed = append(f.landed, path)
	return "landed feat-a into main at 8d41e02", nil
}

// press sends a key to the model.
func press(t *testing.T, m Model, k tea.KeyPressMsg) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(k)
	return next.(Model), cmd
}

func letter(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

func TestAC5_2_KeyNavigation(t *testing.T) {
	f := newFakeEngine()
	m := New(context.Background(), f, Options{})
	next, _ := m.Update(stateMsg(specState()))
	m = next.(Model)

	steps := []struct {
		key      tea.KeyPressMsg
		row, col int
	}{
		{tea.KeyPressMsg{Code: tea.KeyDown}, 1, 0},
		{letter('j'), 2, 0},
		{letter('j'), 2, 0}, // clamped at the last row
		{tea.KeyPressMsg{Code: tea.KeyUp}, 1, 0},
		{letter('k'), 0, 0},
		{letter('k'), 0, 0},
		{tea.KeyPressMsg{Code: tea.KeyRight}, 0, 1},
		{letter('l'), 0, 2},
		{letter('l'), 0, 2},
		{tea.KeyPressMsg{Code: tea.KeyLeft}, 0, 1},
		{letter('h'), 0, 0},
	}
	for i, s := range steps {
		m, _ = press(t, m, s.key)
		if m.ui.row != s.row || m.ui.col != s.col {
			t.Fatalf("step %d (%s): selection (%d,%d), want (%d,%d)", i, s.key.String(), m.ui.row, m.ui.col, s.row, s.col)
		}
	}

	if !m.ui.details {
		t.Fatal("details start shown")
	}
	m, _ = press(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.ui.details || strings.Contains(m.View().Content, "── feat-a × main") {
		t.Fatal("enter didn't hide the detail panel")
	}
	m, _ = press(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.ui.details {
		t.Fatal("enter didn't show the detail panel again")
	}

	// r rechecks the selected cell's agents: one for a base cell, two for a pair.
	m, _ = press(t, m, letter('r'))
	m, _ = press(t, m, letter('l'))
	m, _ = press(t, m, letter('r'))
	want := [][]string{{"aaaaaaaa"}, {"aaaaaaaa", "bbbbbbbb"}}
	if len(f.rechecks) != 2 || !slices.Equal(f.rechecks[0], want[0]) || !slices.Equal(f.rechecks[1], want[1]) {
		t.Fatalf("rechecks %v, want %v", f.rechecks, want)
	}
	if !strings.Contains(m.View().Content, "recheck requested for feat-a and feat-b") {
		t.Fatal("no footer message after r")
	}

	m, _ = press(t, m, letter('?'))
	if !strings.Contains(m.View().Content, "── help") {
		t.Fatal("? didn't open the help panel")
	}

	for _, quit := range []tea.KeyPressMsg{letter('q'), {Code: 'c', Mod: tea.ModCtrl}} {
		_, cmd := press(t, m, quit)
		if cmd == nil {
			t.Fatalf("%s returned no command", quit.String())
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("%s didn't quit", quit.String())
		}
	}
}

func TestSelectionFollowsAgentsLeaving(t *testing.T) {
	m := New(context.Background(), newFakeEngine(), Options{})
	next, _ := m.Update(stateMsg(specState()))
	m = next.(Model)
	m.ui.row, m.ui.col = 2, 2
	smaller := specState()
	smaller.Worktrees = smaller.Worktrees[:1]
	next, _ = m.Update(stateMsg(smaller))
	if m = next.(Model); m.ui.row != 0 || m.ui.col != 0 {
		t.Fatalf("selection (%d,%d) outside a 1-agent matrix", m.ui.row, m.ui.col)
	}
	empty := specState()
	empty.Worktrees = nil
	next, _ = m.Update(stateMsg(empty))
	m, _ = press(t, next.(Model), letter('r'))
	if !strings.Contains(m.View().Content, noAgents) {
		t.Fatal("no empty state")
	}
}

// syncBuffer is a bytes.Buffer safe for the program's writer goroutine.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestRerenderOnStateUpdate(t *testing.T) {
	f := newFakeEngine()
	out := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	p := tea.NewProgram(New(ctx, f, Options{NoColor: true}),
		tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(out),
		tea.WithWindowSize(100, 30), tea.WithoutSignalHandler(), tea.WithFPS(10))
	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		done <- err
	}()
	waitFor := func(text string, within time.Duration) time.Duration {
		t.Helper()
		start := time.Now()
		for !strings.Contains(out.String(), text) {
			if time.Since(start) > within {
				t.Fatalf("%q not drawn within %v", text, within)
			}
			time.Sleep(5 * time.Millisecond)
		}
		return time.Since(start)
	}
	f.updates <- specState()
	waitFor("feat-a", 5*time.Second)

	// The renderer writes only changed cells, so the new text lands on a
	// blank line and repeats no letter: it must appear verbatim.
	next := specState()
	next.Errors = []state.Error{{Message: "zqxwv"}}
	f.updates <- next
	took := waitFor("zqxwv", 200*time.Millisecond) // AC5.2
	t.Logf("re-rendered %v after the state update", took.Round(time.Millisecond))
	cancel()
	if err := <-done; err != nil && !errors.Is(err, tea.ErrProgramKilled) {
		t.Fatal(err)
	}
}

func TestLandKeyConfirmsAndLands(t *testing.T) {
	f := newFakeEngine()
	m := New(context.Background(), f, Options{})
	next, _ := m.Update(stateMsg(specState()))
	m = next.(Model)

	m, _ = press(t, m, letter('L'))
	if !strings.Contains(m.View().Content, "Land feat-a into main? y/N") {
		t.Fatalf("no confirmation:\n%s", m.View().Content)
	}
	m, cmd := press(t, m, letter('n'))
	if cmd != nil || len(f.landed) != 0 || !strings.Contains(m.View().Content, "land cancelled") {
		t.Fatal("anything but y must cancel")
	}

	m, _ = press(t, m, letter('j')) // feat-b's row
	m, _ = press(t, m, letter('L'))
	m, cmd = press(t, m, letter('y'))
	if cmd == nil {
		t.Fatal("y returned no command")
	}
	next, _ = m.Update(cmd())
	m = next.(Model)
	if len(f.landed) != 1 || f.landed[0] != "/w/feat-b" {
		t.Fatalf("landed %v, want feat-b's worktree", f.landed)
	}
	if !strings.Contains(m.View().Content, "landed feat-a into main at 8d41e02") {
		t.Fatal("the result isn't in the footer")
	}
}

func TestNarrationAndSelection(t *testing.T) {
	m := New(context.Background(), newFakeEngine(), Options{})
	st := specState()
	st.Briefs = []state.Brief{{Seq: 1, Worktree: "bbbbbbbb", Text: "Crosscheck: the brief for feat-b"}}
	next, _ := m.Update(stateMsg(st))
	next, _ = next.Update(narrateMsg("Merged, they fail."))
	next, _ = next.Update(selectMsg{row: "feat-b", col: "feat-a"})
	m = next.(Model)
	view := m.View().Content
	if m.ui.row != 1 || m.ui.col != 0 || !strings.Contains(view, "Merged, they fail.") || !strings.Contains(view, "Crosscheck: the brief for feat-b") {
		t.Fatalf("selection (%d,%d), view:\n%s", m.ui.row, m.ui.col, view)
	}
	// Any key returns the detail panel to the cell's own details.
	m, _ = press(t, m, letter('l'))
	if strings.Contains(m.View().Content, "the brief for feat-b") {
		t.Fatal("the brief stayed after a key press")
	}
}
