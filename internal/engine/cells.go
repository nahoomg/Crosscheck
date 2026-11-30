package engine

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/nahoomg/crosscheck/internal/state"
)

// behind reports whether head lacks the base tip (AC2.3).
func (s *scheduler) behind(ctx context.Context, head string) bool {
	if head == "" || s.baseSHA == "" {
		return false
	}
	k := s.baseSHA + " " + head
	if c, ok := s.behinds[k]; ok {
		c.used = s.plans
		return c.val
	}
	contains, err := s.e.repo.IsAncestor(ctx, s.baseSHA, head)
	if err != nil {
		return false
	}
	s.behinds[k] = &cached[bool]{val: !contains, used: s.plans}
	return !contains
}

// changedFiles lists the paths agent id changed relative to base.
func (s *scheduler) changedFiles(ctx context.Context, id string) []string {
	snap := s.agents[id].snapshot
	if snap == "" || s.baseSHA == "" {
		return nil
	}
	k := s.baseSHA + " " + snap
	if c, ok := s.files[k]; ok {
		c.used = s.plans
		return c.val
	}
	files, err := s.e.repo.ChangedFiles(ctx, s.baseSHA, snap)
	if err != nil {
		return nil
	}
	s.files[k] = &cached[[]string]{val: files, used: s.plans}
	return files
}

// buildCells describes every base cell and pair (SPEC §4.6): for each agent
// in path order, its base cell, then its pairs with the agents after it.
func (s *scheduler) buildCells(ctx context.Context, m *matrix) []state.Cell {
	var cells []state.Cell
	for i, a := range s.order {
		cells = append(cells, s.baseCell(ctx, m, a))
		for _, b := range s.order[i+1:] {
			cells = append(cells, s.pairCell(ctx, m, a, b))
		}
	}
	return s.stamp(cells)
}

func (s *scheduler) baseCell(ctx context.Context, m *matrix, id string) state.Cell {
	c := state.Cell{A: id, B: state.BaseID, Kind: state.KindUnknown}
	if s.agents[id].snapshot == "" {
		c.Summary = "waiting for the first snapshot"
		return c
	}
	bm := m.bases[id]
	switch {
	case bm.err != nil:
		c.Summary = "could not merge with " + s.e.cfg.Base + ": " + bm.err.Error()
	case len(bm.conflicts) > 0:
		c.Kind, c.Files, c.Summary = state.KindTextConflict, bm.conflicts, conflictSummary(bm.conflicts)
	default:
		c.Files = s.changedFiles(ctx, id)
		r, status := s.lookup(bm.tree)
		s.fromCheck(&c, r, status)
	}
	return c
}

// fromCheck fills a cell from the check of its merge.
func (s *scheduler) fromCheck(c *state.Cell, r checkResult, status checkStatus) {
	switch status {
	case checked:
		c.Kind, c.Summary, c.OutputTail, c.Flaky = state.KindCheckFail, s.summary(r), outputTail(r), r.flaky
		switch {
		case r.failed != "":
			c.Kind = state.KindUnknown
		case r.passed:
			c.Kind, c.OutputTail = state.KindClean, ""
		}
	case running:
		c.Kind = state.KindChecking
	case queued:
		c.Kind = state.KindChecking
		// Keep showing the previous result, marked stale, until the recheck.
		if old, ok := s.cells[pairKey{c.A, c.B}]; ok && (old.Failing() || old.Kind == state.KindClean || old.Kind == state.KindStale) {
			c.Kind, c.Summary, c.OutputTail, c.Flaky = state.KindStale, old.Summary, old.OutputTail, old.Flaky
		}
	}
}

func (s *scheduler) pairCell(ctx context.Context, m *matrix, a, b string) state.Cell {
	c := state.Cell{A: a, B: b, Kind: state.KindUnknown}
	if s.agents[a].snapshot == "" || s.agents[b].snapshot == "" {
		c.Summary = "waiting for the first snapshot"
		return c
	}
	k := pairKey{a, b}
	if files, ok := m.pairs[k]; ok {
		c.Kind, c.Files, c.Summary = state.KindTextConflict, files, conflictSummary(files)
		return c
	}
	if msg, ok := m.failed[k]; ok {
		c.Summary = "could not merge: " + msg
		return c
	}
	c.Files = union(s.changedFiles(ctx, a), s.changedFiles(ctx, b))
	if out := firstLeftOut(m, a, b); out != "" {
		c.Summary = fmt.Sprintf("not checked: %s was left out of the all-in merge because %s", s.label(out), m.allIn.left[out])
		return c
	}
	r, status := s.lookup(m.allIn.tree)
	if status == checked && r.failed == "" && !r.passed {
		// Which pairs cause an all-in failure is found by attribution.
		ar, done := s.attrs[attrPrefix+m.allIn.tree]
		if !done {
			c.Kind = state.KindChecking
			return c
		}
		v, ok := ar.pairs[k]
		switch {
		case !ok:
			c.Summary = "not attributed"
		case v.kind == state.KindUnknown:
			c.Summary = v.summary
		default:
			s.fromCheck(&c, v.result, checked)
			c.Kind = v.kind
			if v.kind == state.KindClean {
				c.OutputTail = ""
			}
		}
		return c
	}
	// When the all-in merge passes, every pair among its members passes too.
	s.fromCheck(&c, r, status)
	return c
}

// firstLeftOut returns whichever of a and b isn't an all-in member, or "".
func firstLeftOut(m *matrix, a, b string) string {
	switch {
	case !m.inAllIn(a):
		return a
	case !m.inAllIn(b):
		return b
	}
	return ""
}

// stamp gives each cell the time it last changed: a cell equal to the one
// built last time keeps that cell's time.
func (s *scheduler) stamp(cells []state.Cell) []state.Cell {
	t := now()
	next := make(map[pairKey]state.Cell, len(cells))
	for i := range cells {
		k := pairKey{cells[i].A, cells[i].B}
		if old, ok := s.cells[k]; ok {
			cells[i].UpdatedAt = old.UpdatedAt
			if reflect.DeepEqual(old, cells[i]) {
				next[k] = cells[i]
				continue
			}
		}
		cells[i].UpdatedAt = t
		next[k] = cells[i]
	}
	s.cells = next
	return cells
}

// conflictSummary is the summary of a text conflict cell (SPEC §11.1).
func conflictSummary(files []string) string {
	return state.Truncate("text conflict in "+strings.Join(files, ", "), 200)
}

// union merges two path lists into one sorted list without duplicates.
func union(a, b []string) []string {
	all := append(slices.Clone(a), b...)
	slices.Sort(all)
	return slices.Compact(all)
}
