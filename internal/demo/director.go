package demo

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/nahoomg/crosscheck/internal/state"
)

// Engine is what the director needs from the engine; the CLI passes the
// real engine in.
type Engine interface {
	Subscribe() <-chan state.State
	// Land lands the branch of the worktree at path and returns the line
	// to show.
	Land(ctx context.Context, path string) (string, error)
}

// UI is where the tour is shown: the dashboard, or plain lines.
type UI interface {
	Narrate(line string)
	// Select selects the cell of agents row and col, by branch name, and
	// shows row's latest brief.
	Select(row, col string)
}

// The tour's narration (SPEC §4.7).
const (
	lineStart   = "Two agents are working in their own worktrees: feat-a and feat-b."
	lineRename  = "feat-a renames user_email to user_primary_email and updates its callers."
	lineUseOld  = "feat-b adds bin/invoice.sh, which still calls user_email. git sees no conflict."
	lineRed     = "Merged, they fail. feat-b gets this brief on its next tool call."
	lineLandA   = "feat-a lands. main stays green."
	lineBaseRed = "main moved, so feat-b now fails against it, and its agent is told why."
	lineFixB    = "feat-b rebases onto main and switches to user_primary_email."
	lineLandB   = "feat-b lands. main is green, and nobody merged a broken build."
	lineEnd     = "Demo finished. Press q to quit. In your own repo: crosscheck init, then crosscheck watch."
)

// Narration lists the tour's lines in order.
func Narration() []string {
	return []string{lineStart, lineRename, lineUseOld, lineRed, lineLandA, lineBaseRed, lineFixB, lineLandB, lineEnd}
}

// maxWait bounds every wait for the engine (SPEC §4.7).
const maxWait = 30 * time.Second

// Play runs the tour in dir, which Setup prepared, while eng watches
// dir/main. It returns an error naming the step when a wait runs past 30 s.
func Play(ctx context.Context, dir string, eng Engine, ui UI) error {
	updates := eng.Subscribe()
	var st state.State
	wait := func(what string, done func(state.State) bool) error {
		deadline := time.NewTimer(maxWait)
		defer deadline.Stop()
		for !done(st) {
			select {
			case st = <-updates:
			case <-deadline.C:
				return fmt.Errorf("waited more than %s for %s", maxWait, what)
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}
	pause := func(d time.Duration) error {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	step := func(err error, what string) error {
		if err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		return nil
	}

	ui.Narrate(lineStart)
	if err := wait("the first results", func(s state.State) bool { return s.AllIn.Result == state.ResultPass }); err != nil {
		return err
	}
	if err := pause(3 * time.Second); err != nil {
		return err
	}
	ui.Narrate(lineRename)
	if err := step(Rename(ctx, dir), "renaming in feat-a"); err != nil {
		return err
	}
	if err := pause(6 * time.Second); err != nil {
		return err
	}
	ui.Narrate(lineUseOld)
	if err := step(UseOld(ctx, dir), "adding bin/invoice.sh in feat-b"); err != nil {
		return err
	}
	if err := wait("feat-a × feat-b to turn red", pairFails); err != nil {
		return err
	}
	ui.Select("feat-b", "feat-a")
	ui.Narrate(lineRed)
	if err := pause(6 * time.Second); err != nil {
		return err
	}
	if err := step(CommitA(ctx, dir), "committing feat-a"); err != nil {
		return err
	}
	if _, err := eng.Land(ctx, featA(dir)); err != nil {
		return fmt.Errorf("landing feat-a: %w", err)
	}
	ui.Narrate(lineLandA)
	if err := wait("feat-b's base cell to turn red", baseFails("feat-b")); err != nil {
		return err
	}
	ui.Narrate(lineBaseRed)
	if err := pause(6 * time.Second); err != nil {
		return err
	}
	ui.Narrate(lineFixB)
	if err := step(FixB(ctx, dir), "fixing feat-b"); err != nil {
		return err
	}
	if err := wait("every cell to turn green", allGreen); err != nil {
		return err
	}
	before := st.Base.SHA
	if _, err := eng.Land(ctx, featB(dir)); err != nil {
		return fmt.Errorf("landing feat-b: %w", err)
	}
	ui.Narrate(lineLandB)
	if err := wait("main to move with every cell green", func(s state.State) bool {
		return s.Base.SHA != before && allGreen(s)
	}); err != nil {
		return err
	}
	ui.Narrate(lineEnd)
	return nil
}

// pairFails reports whether the two agents' pair cell fails the check.
func pairFails(s state.State) bool {
	for _, c := range s.Cells {
		if !c.IsBase() && c.Kind == state.KindCheckFail {
			return true
		}
	}
	return false
}

// baseFails reports whether label's base cell fails the check.
func baseFails(label string) func(state.State) bool {
	return func(s state.State) bool {
		for _, c := range s.Cells {
			if c.IsBase() && c.Kind == state.KindCheckFail && s.Label(c.A) == label {
				return true
			}
		}
		return false
	}
}

// allGreen reports whether every cell is clean and the all-in merge passes.
func allGreen(s state.State) bool {
	if len(s.Cells) == 0 || s.AllIn.Result != state.ResultPass {
		return false
	}
	for _, c := range s.Cells {
		if c.Kind != state.KindClean {
			return false
		}
	}
	return true
}

// Lines is a UI that prints the narration as plain lines (demo --headless).
type Lines struct{ W io.Writer }

// Narrate prints line.
func (l Lines) Narrate(line string) { _, _ = fmt.Fprintln(l.W, line) }

// Select does nothing: plain output has no cells to select.
func (Lines) Select(string, string) {}
