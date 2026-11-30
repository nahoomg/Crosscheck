// Package tui is the crosscheck watch dashboard: a Bubble Tea v2 program
// that shows the engine's state as it changes. It reads state only; it asks
// the engine for rechecks through the small interface it declares.
package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nahoomg/crosscheck/internal/state"
)

// Engine is what the dashboard needs from the engine. The CLI passes the
// real engine in.
type Engine interface {
	Subscribe() <-chan state.State
	Recheck(ids ...string)
	// Land lands the branch of the worktree at path and returns the line
	// to show, such as "landed feat-a into main at 8d41e02".
	Land(ctx context.Context, path string) (string, error)
}

// Options adjust the dashboard.
type Options struct {
	NoColor bool // NO_COLOR is set
}

// Model is the dashboard's Bubble Tea model.
type Model struct {
	ctx      context.Context
	eng      Engine
	updates  <-chan state.State
	st       state.State
	ui       ui
	landPath string // the worktree a pending confirmation would land
}

type (
	stateMsg  state.State
	tickMsg   time.Time
	landedMsg struct {
		text string
		err  error
	}
	// narrateMsg sets the narration line (crosscheck demo).
	narrateMsg string
	// selectMsg selects the cell of two agents, by label, and shows the
	// row agent's brief in the detail panel (crosscheck demo).
	selectMsg struct{ row, col string }
)

// New returns a dashboard fed by eng's state updates.
func New(ctx context.Context, eng Engine, opts Options) Model {
	return Model{
		ctx:     ctx,
		eng:     eng,
		updates: eng.Subscribe(),
		ui:      ui{details: true, color: !opts.NoColor, styled: true, canLand: true, now: time.Now()},
	}
}

// Init starts listening for state and the clock that keeps ages current.
func (m Model) Init() tea.Cmd { return tea.Batch(m.wait(), tick()) }

// wait delivers the next state update.
func (m Model) wait() tea.Cmd {
	ch := m.updates
	return func() tea.Msg {
		st, ok := <-ch
		if !ok {
			return nil
		}
		return stateMsg(st)
	}
}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Update applies a message.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case stateMsg:
		m.st, m.ui.haveState = state.State(msg), true
		m.clamp()
		return m, m.wait()
	case tickMsg:
		m.ui.now = time.Time(msg)
		return m, tick()
	case tea.WindowSizeMsg:
		m.ui.width, m.ui.height = msg.Width, msg.Height
	case landedMsg:
		m.ui.message = msg.text
		if msg.err != nil {
			m.ui.message = "land failed: " + msg.err.Error()
		}
	case narrateMsg:
		m.ui.narration = string(msg)
	case selectMsg:
		for i, w := range m.st.Worktrees {
			if w.Label() == msg.row {
				m.ui.row = i
			}
			if w.Label() == msg.col {
				m.ui.col = i
			}
		}
		m.ui.details, m.ui.help, m.ui.brief = true, false, true
	case tea.KeyPressMsg:
		if m.ui.confirm != "" {
			return m.answer(msg)
		}
		return m.key(msg)
	}
	return m, nil
}

// answer handles the reply to "Land X into Y? y/N": only y lands.
func (m Model) answer(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.ui.confirm = ""
	if s := msg.String(); s != "y" && s != "Y" {
		m.ui.message = "land cancelled"
		return m, nil
	}
	m.ui.message = "landing " + m.landPath + "…"
	ctx, eng, path := m.ctx, m.eng, m.landPath
	return m, func() tea.Msg {
		text, err := eng.Land(ctx, path)
		return landedMsg{text: text, err: err}
	}
}

// key handles the keys in SPEC §4.5 and AC5.2.
func (m Model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.ui.message, m.ui.brief = "", false
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "up", "k":
		m.ui.row--
	case "down", "j":
		m.ui.row++
	case "left", "h":
		m.ui.col--
	case "right", "l":
		m.ui.col++
	case "enter":
		m.ui.details = !m.ui.details
	case "?":
		m.ui.help = !m.ui.help
	case "r":
		if ids, labels := m.selectedAgents(); len(ids) > 0 {
			m.eng.Recheck(ids...)
			m.ui.message = "recheck requested for " + strings.Join(labels, " and ")
		}
	case "L", "shift+l":
		if len(m.st.Worktrees) > 0 {
			w := m.st.Worktrees[m.ui.row]
			m.landPath = w.Path
			m.ui.confirm = "Land " + w.Label() + " into " + m.st.Base.Name + "? y/N"
		}
	}
	m.clamp()
	return m, nil
}

// selectedAgents returns the agents of the selected cell: one for a base
// cell, two for a pair.
func (m Model) selectedAgents() (ids, labels []string) {
	if len(m.st.Worktrees) == 0 {
		return nil, nil
	}
	a := m.st.Worktrees[m.ui.row]
	ids, labels = []string{a.ID}, []string{a.Label()}
	if m.ui.col != m.ui.row {
		b := m.st.Worktrees[m.ui.col]
		ids, labels = append(ids, b.ID), append(labels, b.Label())
	}
	return ids, labels
}

// clamp keeps the selection inside the matrix as agents come and go.
func (m *Model) clamp() {
	last := max(len(m.st.Worktrees)-1, 0)
	m.ui.row = min(max(m.ui.row, 0), last)
	m.ui.col = min(max(m.ui.col, 0), last)
}

// View renders the dashboard on the alternate screen.
func (m Model) View() tea.View {
	v := tea.NewView(render(m.st, m.ui))
	v.AltScreen = true
	v.WindowTitle = "crosscheck"
	return v
}

// Dashboard is a dashboard that other code can drive while it runs, as
// crosscheck demo does.
type Dashboard struct {
	ctx context.Context
	p   *tea.Program
}

// NewDashboard returns a dashboard fed by eng. Redraws are capped at 10 per
// second (SPEC §7).
func NewDashboard(ctx context.Context, eng Engine, opts Options) *Dashboard {
	return &Dashboard{ctx: ctx, p: tea.NewProgram(New(ctx, eng, opts), tea.WithContext(ctx), tea.WithFPS(10))}
}

// Run shows the dashboard until the user quits or the context ends.
func (d *Dashboard) Run() error {
	_, err := d.p.Run()
	if errors.Is(err, tea.ErrProgramKilled) && d.ctx.Err() != nil {
		return nil
	}
	return err
}

// Narrate shows line above the footer.
func (d *Dashboard) Narrate(line string) { d.p.Send(narrateMsg(line)) }

// Select selects the cell of agents row and col, by branch name, and shows
// row's latest brief.
func (d *Dashboard) Select(row, col string) { d.p.Send(selectMsg{row: row, col: col}) }

// Quit ends the dashboard.
func (d *Dashboard) Quit() { d.p.Quit() }

// Run shows the dashboard until the user quits or ctx ends.
func Run(ctx context.Context, eng Engine, opts Options) error {
	return NewDashboard(ctx, eng, opts).Run()
}
