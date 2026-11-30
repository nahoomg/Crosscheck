package cli

import (
	"fmt"
	"strings"

	"github.com/nahoomg/crosscheck/internal/state"
)

// noAgents is shown when there are no agent worktrees (AC5.1).
const noAgents = "No agent worktrees yet. Create one with: git worktree add ../feat-x -b feat-x"

// renderStatus prints the matrix as aligned text, then one line for each
// failing or unexplained cell and the newest errors.
func renderStatus(st state.State) string {
	var b strings.Builder
	n := len(st.Worktrees)
	if n == 0 {
		b.WriteString(noAgents + "\n")
		return b.String()
	}
	fmt.Fprintf(&b, "crosscheck · base %s@%s · %d %s · all-in %s\n",
		st.Base.Name, short(st.Base.SHA), n, plural(n, "agent"), resultGlyph(st.AllIn.Result))

	rows := make([]string, n)
	grid := make([][]string, n)
	for i, wi := range st.Worktrees {
		rows[i] = wi.Label()
		if wi.Behind {
			rows[i] += " ↓"
		}
		grid[i] = make([]string, n)
		for j, wj := range st.Worktrees {
			if i == j {
				c, ok := st.Cell(wi.ID, state.BaseID)
				grid[i][j] = cellText(c, ok, true)
			} else {
				c, ok := st.Cell(wi.ID, wj.ID)
				grid[i][j] = cellText(c, ok, false)
			}
		}
	}
	first := 0
	for _, r := range rows {
		first = max(first, displayWidth(r))
	}
	widths := make([]int, n)
	for j, w := range st.Worktrees {
		widths[j] = displayWidth(w.Label())
		for i := range n {
			widths[j] = max(widths[j], displayWidth(grid[i][j]))
		}
	}
	line := func(label string, cols []string) {
		parts := []string{pad(label, first)}
		for j, c := range cols {
			parts = append(parts, pad(c, widths[j]))
		}
		b.WriteString(strings.TrimRight(strings.Join(parts, "   "), " ") + "\n")
	}
	header := make([]string, n)
	for j, w := range st.Worktrees {
		header[j] = w.Label()
	}
	line("", header)
	for i := range n {
		line(rows[i], grid[i])
	}

	details := cellDetails(st, st.Cells)
	if len(details) > 0 {
		b.WriteString("\n" + strings.Join(details, ""))
	}
	writeErrors(&b, st)
	return b.String()
}

// renderWorktreeStatus lists one agent's cells, for status --worktree.
func renderWorktreeStatus(st state.State, w state.Worktree) string {
	var b strings.Builder
	behind := ""
	if w.Behind {
		behind = ", behind " + st.Base.Name
	}
	fmt.Fprintf(&b, "%s (worktree %s%s)\n", w.Label(), w.Path, behind)
	labelWidth := 0
	for _, c := range st.Cells {
		labelWidth = max(labelWidth, displayWidth(st.Label(c.Other(w.ID))))
	}
	for _, c := range st.Cells {
		text := cellText(c, true, c.IsBase())
		fmt.Fprintf(&b, "  × %s  %s  %s\n", pad(st.Label(c.Other(w.ID)), labelWidth), pad(text, 8), state.Sanitize(c.Summary))
	}
	writeErrors(&b, st)
	return b.String()
}

// cellDetails describes each cell that fails or has no result, with the
// first line of its output.
func cellDetails(st state.State, cells []state.Cell) []string {
	var lines []string
	for _, c := range cells {
		if !c.Failing() && (c.Kind != state.KindUnknown || c.Summary == "") {
			continue
		}
		line := fmt.Sprintf("%s × %s: %s\n", st.Label(c.A), st.Label(c.B), state.Sanitize(c.Summary))
		if out := firstLine(c.OutputTail); out != "" {
			line += "  " + out + "\n"
		}
		lines = append(lines, line)
	}
	return lines
}

func writeErrors(b *strings.Builder, st state.State) {
	for i := len(st.Errors) - 1; i >= 0 && i >= len(st.Errors)-3; i-- {
		fmt.Fprintf(b, "error: %s\n", state.Truncate(firstLine(st.Errors[i].Message), 200))
	}
}

// Glyphs for cell kinds (SPEC §4.5).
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

// cellText is how a cell appears in the matrix. Base cells sit on the
// diagonal and say so.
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

func firstLine(s string) string {
	for _, l := range strings.Split(state.Sanitize(s), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return state.Truncate(l, 160)
		}
	}
	return ""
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

func pad(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-displayWidth(s)))
}

// displayWidth counts terminal columns: wide characters such as ⌛ take two.
func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += runeWidth(r)
	}
	return w
}

func runeWidth(r rune) int {
	switch {
	case r == 0x231A || r == 0x231B,
		r >= 0x1100 && r <= 0x115F,
		r >= 0x2E80 && r <= 0xA4CF,
		r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF,
		r >= 0xFE30 && r <= 0xFE4F,
		r >= 0xFF00 && r <= 0xFF60,
		r >= 0xFFE0 && r <= 0xFFE6,
		r >= 0x1F300 && r <= 0x1FAFF,
		r >= 0x20000 && r <= 0x3FFFD:
		return 2
	}
	return 1
}
