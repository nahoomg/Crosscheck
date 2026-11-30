package engine

import (
	"context"
	"reflect"
	"slices"

	"github.com/nahoomg/crosscheck/internal/state"
)

// buildState assembles the state file from the scheduler's knowledge.
func (s *scheduler) buildState(ctx context.Context, m *matrix) state.State {
	cells := s.buildCells(ctx, m)
	s.noticeTransitions(ctx, m, cells)
	st := state.State{
		Version: state.Version,
		Base:    state.Base{Name: s.e.cfg.Base, SHA: s.baseSHA},
		AllIn:   s.buildAllIn(m),
		Cells:   cells,
		Briefs:  slices.Clone(s.briefs),
		Errors:  slices.Clone(s.errs),
	}
	for _, id := range s.order {
		a := s.agents[id]
		activity := state.ActivityQuiet
		if a.editing {
			activity = state.ActivityEditing
		}
		st.Worktrees = append(st.Worktrees, state.Worktree{
			ID: id, Path: a.wt.Path, Branch: a.wt.Branch, Head: a.wt.Head,
			Snapshot: a.snapshot, Gen: a.gen, Activity: activity, Behind: s.behind(ctx, a.wt.Head),
		})
	}
	return st
}

// buildAllIn describes the all-in merge and its check.
func (s *scheduler) buildAllIn(m *matrix) state.AllIn {
	a := state.AllIn{Members: slices.Clone(m.allIn.members), Result: state.ResultUnknown}
	if m.allIn.tree != "" {
		switch r, status := s.lookup(m.allIn.tree); status {
		case checked:
			a.Summary = s.summary(r)
			switch {
			case r.failed != "":
			case r.passed:
				a.Result = state.ResultPass
			default:
				a.Result, a.OutputTail = state.ResultFail, outputTail(r)
			}
		case running, queued:
			a.Result = state.ResultChecking
		}
	}
	// Keep the time of the last change, like cells do.
	last := s.published
	if last == nil {
		last = s.prev
	}
	a.UpdatedAt = now()
	if last != nil {
		old := last.AllIn
		a.UpdatedAt = old.UpdatedAt
		if !reflect.DeepEqual(old, a) {
			a.UpdatedAt = now()
		}
	}
	return a
}

// publish writes st and sends it to subscribers, unless it equals the last
// state written apart from its timestamp.
func (s *scheduler) publish(st state.State) error {
	if s.published != nil && sameState(*s.published, st) {
		return nil
	}
	st.UpdatedAt = now()
	if err := s.e.store.Write(st); err != nil {
		return err
	}
	s.published = &st
	s.e.notify(st)
	return nil
}

func sameState(a, b state.State) bool {
	a.UpdatedAt, b.UpdatedAt = b.UpdatedAt, a.UpdatedAt
	return reflect.DeepEqual(a, b)
}
