package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/nahoomg/crosscheck/internal/state"
)

// noAgents is shown when there are no agent worktrees (AC5.1).
const noAgents = "No agent worktrees yet. Create one with: git worktree add ../feat-x -b feat-x"

// ui is the dashboard's own state: the screen, the selection and what's
// shown. The engine's state is separate.
type ui struct {
	width, height int
	row, col      int  // the selected cell's agents by index; row == col is the base cell
	details       bool // show the detail panel
	help          bool // show the help panel instead
	brief         bool // the detail panel shows the row agent's latest brief
	color         bool // false when NO_COLOR is set
	styled        bool // false renders plain text, for golden files
	canLand       bool // the L key is available
	haveState     bool
	now           time.Time
	narration     string // the demo's narration line
	message       string // a result to show in the footer
	confirm       string // a yes/no question in place of the footer
}

// Colours of the glyphs (SPEC §4.5).
var (
	green  = lipgloss.Color("2")
	red    = lipgloss.Color("1")
	yellow = lipgloss.Color("3")
	blue   = lipgloss.Color("4")
	grey   = lipgloss.Color("8")
)

// style applies a colour (when colours are on) and attributes to s.
func (u ui) style(s string, fg color.Color, bold, reverse bool) string {
	if !u.styled || s == "" {
		return s
	}
	st := lipgloss.NewStyle().Bold(bold).Reverse(reverse)
	if u.color && fg != nil {
		st = st.Foreground(fg)
	}
	return st.Render(s)
}

// render draws the whole dashboard (SPEC §4.5). It's a pure function of the
// engine's state and the dashboard's own, so tests can render it directly.
func render(st state.State, u ui) string {
	width, height := u.width, u.height
	if width <= 0 {
		width = 100
	}
	if height <= 0 {
		height = 30
	}
	var body []string
	switch {
	case !u.haveState:
		body = []string{"Taking first snapshots"}
	case len(st.Worktrees) == 0:
		body = []string{noAgents}
	default:
		body = matrix(st, u, width)
		if firstSnapshotsPending(st) {
			body = append(body, "Taking first snapshots")
		}
	}

	var bottom []string
	if line := errorLine(st, width); line != "" && u.haveState {
		bottom = append(bottom, u.style(line, red, false, false))
	}
	if u.narration != "" {
		bottom = append(bottom, u.style(fit(u.narration, width), nil, true, false))
	}
	bottom = append(bottom, footer(u, width))

	room := height - 1 - len(body) - len(bottom)
	if u.haveState && len(st.Worktrees) > 0 && room > 1 {
		switch {
		case u.help:
			body = append(body, take(helpPanel(width), room)...)
		case u.details:
			body = append(body, take(detailPanel(st, u, width), room)...)
		}
	}
	lines := append([]string{header(st, u, width)}, body...)
	for len(lines)+len(bottom) < height {
		lines = append(lines, "")
	}
	return strings.Join(append(lines, bottom...), "\n")
}

func header(st state.State, u ui, width int) string {
	left := "crosscheck"
	if u.haveState && st.Base.Name != "" {
		left += fmt.Sprintf(" · base %s@%s · %d %s · all-in %s",
			st.Base.Name, short(st.Base.SHA), len(st.Worktrees), plural(len(st.Worktrees), "agent"), resultGlyph(st.AllIn.Result))
		if n := checksRunning(st); n > 0 {
			left += fmt.Sprintf(" · %d %s running", n, plural(n, "check"))
		}
	}
	right := "? help"
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return fit(left, width)
	}
	return left + strings.Repeat(" ", gap) + right
}

// checksRunning estimates the checks in progress from the cells: the all-in
// check, each base cell being checked, and an attribution.
func checksRunning(st state.State) int {
	n := 0
	if st.AllIn.Result == state.ResultChecking {
		n++
	}
	attributing := false
	for _, c := range st.Cells {
		if c.Kind != state.KindChecking {
			continue
		}
		if c.IsBase() {
			n++
		} else if st.AllIn.Result == state.ResultFail {
			attributing = true
		}
	}
	if attributing {
		n++
	}
	return n
}

func firstSnapshotsPending(st state.State) bool {
	for _, w := range st.Worktrees {
		if w.Snapshot == "" {
			return true
		}
	}
	return false
}

// matrix draws the header row and one row per agent; the diagonal holds
// base cells.
func matrix(st state.State, u ui, width int) []string {
	n := len(st.Worktrees)
	rowLabel := func(w state.Worktree) string {
		if w.Behind {
			return w.Label() + " ↓"
		}
		return w.Label()
	}
	first, col := 10, 10
	texts := make([][]string, n)
	for i, wi := range st.Worktrees {
		first = max(first, lipgloss.Width(rowLabel(wi)))
		col = max(col, lipgloss.Width(wi.Label()))
		texts[i] = make([]string, n)
		for j, wj := range st.Worktrees {
			b := wj.ID
			if i == j {
				b = state.BaseID
			}
			c, ok := st.Cell(wi.ID, b)
			texts[i][j] = cellText(c, ok, i == j)
			col = max(col, lipgloss.Width(texts[i][j]))
		}
	}
	first, col = first+4, col+4
	if first+n*col > width {
		col = max(8, (width-first)/n)
	}
	lines := []string{strings.Repeat(" ", first)}
	for _, w := range st.Worktrees {
		lines[0] += pad(fit(w.Label(), col-2), col)
	}
	lines[0] = strings.TrimRight(lines[0], " ")
	for i, wi := range st.Worktrees {
		line := pad(fit(rowLabel(wi), first-2), first)
		for j := range st.Worktrees {
			text := fit(texts[i][j], col-2)
			styled := u.style(text, glyphColor(cellKind(st, i, j)), false, i == u.row && j == u.col)
			line += styled + strings.Repeat(" ", max(0, col-lipgloss.Width(text)))
		}
		lines = append(lines, strings.TrimRight(line, " "))
	}
	return lines
}

func cellKind(st state.State, i, j int) string {
	b := st.Worktrees[j].ID
	if i == j {
		b = state.BaseID
	}
	if c, ok := st.Cell(st.Worktrees[i].ID, b); ok {
		return c.Kind
	}
	return state.KindUnknown
}

// cellText is how a cell appears in the matrix.
func cellText(c state.Cell, ok, diagonal bool) string {
	kind := state.KindUnknown
	if ok {
		kind = c.Kind
	}
	s := glyph(kind)
	switch {
	case diagonal:
		s += " base"
	case kind == state.KindCheckFail:
		s += " check"
	case kind == state.KindTextConflict:
		s += " text"
	}
	if ok && c.Flaky && kind == state.KindClean {
		s += " flaky?"
	}
	return s
}

func glyph(kind string) string {
	switch kind {
	case state.KindClean:
		return "✓"
	case state.KindCheckFail:
		return "✗"
	case state.KindTextConflict:
		return "⚠"
	case state.KindChecking:
		return "⟳"
	case state.KindStale:
		return "⌛"
	default:
		return "·"
	}
}

func glyphColor(kind string) color.Color {
	switch kind {
	case state.KindClean:
		return green
	case state.KindCheckFail:
		return red
	case state.KindTextConflict:
		return yellow
	case state.KindChecking:
		return blue
	default:
		return grey
	}
}

func resultGlyph(result string) string {
	switch result {
	case state.ResultPass:
		return "✓"
	case state.ResultFail:
		return "✗"
	case state.ResultChecking:
		return "⟳"
	default:
		return "·"
	}
}

// selected returns the selected cell and the agents it involves.
func selected(st state.State, u ui) (state.Cell, state.Worktree, state.Worktree, bool) {
	if u.row >= len(st.Worktrees) || u.col >= len(st.Worktrees) {
		return state.Cell{}, state.Worktree{}, state.Worktree{}, false
	}
	a, b := st.Worktrees[u.row], st.Worktrees[u.col]
	other := b.ID
	if u.row == u.col {
		other = state.BaseID
	}
	c, ok := st.Cell(a.ID, other)
	return c, a, b, ok
}

// detailPanel describes the selected cell: what happened, the check output
// and the files each side changed, or the row agent's latest brief.
func detailPanel(st state.State, u ui, width int) []string {
	c, a, b, ok := selected(st, u)
	otherLabel := b.Label()
	if u.row == u.col {
		otherLabel = st.Base.Name
	}
	title := fmt.Sprintf("── %s × %s · %s", a.Label(), otherLabel, describe(c, ok))
	if ok && !c.UpdatedAt.IsZero() && !u.now.IsZero() {
		title += " " + ago(u.now.Sub(c.UpdatedAt))
	}
	lines := []string{rule(title+" ", width)}
	if u.brief {
		if br, found := st.LatestBrief(a.ID); found {
			for _, l := range strings.Split(state.Sanitize(br.Text), "\n") {
				lines = append(lines, fit(l, width))
			}
			return lines
		}
	}
	if !ok {
		return append(lines, "not checked yet")
	}
	if c.Summary != "" {
		lines = append(lines, fit(state.Sanitize(c.Summary), width))
	}
	if c.Kind != state.KindClean {
		for _, l := range strings.Split(state.Sanitize(c.OutputTail), "\n") {
			if l = strings.TrimRight(l, " "); strings.TrimSpace(l) != "" {
				lines = append(lines, fit(l, width))
			}
		}
	}
	if files := changedLine(st, a, b, u.row == u.col); files != "" && c.Kind != state.KindTextConflict {
		lines = append(lines, fit(files, width))
	}
	return lines
}

func describe(c state.Cell, ok bool) string {
	if !ok {
		return "not checked"
	}
	switch c.Kind {
	case state.KindClean:
		if c.Flaky {
			return "passed on retry"
		}
		return "passed"
	case state.KindCheckFail:
		return "check failed"
	case state.KindTextConflict:
		return "text conflict"
	case state.KindChecking:
		return "checking"
	case state.KindStale:
		return "stale, recheck queued"
	default:
		return "not checked"
	}
}

// changedLine lists the files each side changed, from their base cells.
func changedLine(st state.State, a, b state.Worktree, diagonal bool) string {
	files := func(w state.Worktree) string {
		c, ok := st.Cell(w.ID, state.BaseID)
		if !ok || len(c.Files) == 0 {
			return ""
		}
		return w.Label() + " changed: " + strings.Join(c.Files, ", ")
	}
	parts := []string{files(a)}
	if !diagonal {
		parts = append(parts, files(b))
	}
	var nonEmpty []string
	for _, p := range parts {
		if p != "" {
			nonEmpty = append(nonEmpty, state.Sanitize(p))
		}
	}
	return strings.Join(nonEmpty, " · ")
}

func helpPanel(width int) []string {
	return []string{
		rule("── help ", width),
		"←↑↓→ or hjkl  move the selection",
		"enter         show or hide the details of the selected cell",
		"r             recheck the agents of the selected cell",
		"L             land the selected row's branch (asks first)",
		"?             show or hide this help",
		"q             quit",
		fit("✓ clean · ✗ check failed · ⚠ text conflict · ⟳ checking · ⌛ stale · · not checked · flaky? passed on retry · ↓ behind base", width),
	}
}

func errorLine(st state.State, width int) string {
	if len(st.Errors) == 0 {
		return ""
	}
	var msgs []string
	for i := len(st.Errors) - 1; i >= 0; i-- {
		msgs = append(msgs, strings.ReplaceAll(state.Sanitize(st.Errors[i].Message), "\n", " "))
	}
	return fit("error: "+strings.Join(msgs, " · "), width)
}

func footer(u ui, width int) string {
	switch {
	case u.confirm != "":
		return fit(u.confirm, width)
	case u.message != "":
		return fit(u.message, width)
	}
	keys := "── ←↑↓→/hjkl move · enter details · r recheck"
	if u.canLand {
		keys += " · L land row branch"
	}
	return fit(keys+" · q quit ──", width)
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
}

// rule extends a title with ─ to the full width.
func rule(title string, width int) string {
	return fit(title+strings.Repeat("─", max(0, width-lipgloss.Width(title))), width)
}

func take(lines []string, n int) []string {
	if len(lines) > n {
		return lines[:n]
	}
	return lines
}

// fit cuts s to at most width columns, ending with … when it cuts.
func fit(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw > width-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String() + "…"
}

func pad(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-lipgloss.Width(s)))
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
