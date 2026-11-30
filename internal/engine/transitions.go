package engine

import (
	"context"
	"slices"

	"github.com/nahoomg/crosscheck/internal/state"
)

// definitive is a cell's last decided kind and what it was decided against,
// so briefs come from changes, never from a failure that persists.
type definitive struct {
	kind         string
	base         string
	snapA, snapB string
}

// decided reports whether a kind is a result rather than a wait.
func decided(kind string) bool {
	return kind == state.KindClean || kind == state.KindCheckFail || kind == state.KindTextConflict
}

// seedDefinitives takes the decided cells of the state found at startup as
// the starting point for transitions (SPEC §5.4).
func (s *scheduler) seedDefinitives(st state.State) {
	snap := func(id string) string {
		if w, ok := st.Worktree(id); ok {
			return w.Snapshot
		}
		return ""
	}
	for _, c := range st.Cells {
		if decided(c.Kind) {
			s.defs[pairKey{c.A, c.B}] = definitive{kind: c.Kind, base: st.Base.SHA, snapA: snap(c.A), snapB: snap(c.B)}
		}
	}
	s.briefSeq = st.MaxSeq()
}

// noticeTransitions compares each decided cell with its last decided kind
// and writes the briefs SPEC §6.7 lists for the changes.
func (s *scheduler) noticeTransitions(ctx context.Context, m *matrix, cells []state.Cell) {
	snap := func(id string) string {
		if a, ok := s.agents[id]; ok {
			return a.snapshot
		}
		return ""
	}
	for _, c := range cells {
		if !decided(c.Kind) {
			continue
		}
		k := pairKey{c.A, c.B}
		old, had := s.defs[k]
		cur := definitive{kind: c.Kind, base: s.baseSHA, snapA: snap(c.A), snapB: snap(c.B)}
		s.defs[k] = cur
		if had && old.kind == c.Kind {
			continue
		}
		switch {
		case c.IsBase():
			// Only base moving under an unchanged snapshot is news: an
			// agent's unfinished work often fails, and the dashboard shows it.
			if had && old.kind == state.KindClean && c.Failing() && old.snapA == cur.snapA && old.base != cur.base {
				s.briefBaseMoved(ctx, m, c, old.base)
			}
		case c.Kind == state.KindCheckFail:
			s.briefPairFail(ctx, m, c.A, c.B)
			s.briefPairFail(ctx, m, c.B, c.A)
		case c.Kind == state.KindTextConflict:
			s.addBrief(c.A, conflictBrief(s.label(c.A), s.agents[c.A].wt.Path, s.label(c.B), c.Files))
			s.addBrief(c.B, conflictBrief(s.label(c.B), s.agents[c.B].wt.Path, s.label(c.A), c.Files))
		}
	}
}

func (s *scheduler) briefPairFail(ctx context.Context, m *matrix, to, other string) {
	r := s.pairResult(m, m.key(to, other))
	text := pairFailBrief(s.label(to), s.agents[to].wt.Path, s.label(other), s.e.cfg.Check, r,
		s.e.cfg.CheckTimeout, s.changedFiles(ctx, other), s.recentCommits(ctx, other))
	s.addBrief(to, text)
}

func (s *scheduler) briefBaseMoved(ctx context.Context, m *matrix, c state.Cell, oldBase string) {
	subjects, err := s.e.repo.LogSubjects(ctx, oldBase, s.baseSHA, 3, true)
	if err != nil {
		subjects = nil
	}
	a := s.agents[c.A]
	if c.Kind == state.KindTextConflict {
		s.addBrief(c.A, baseConflictBrief(a.wt.Label(), a.wt.Path, s.e.cfg.Base, oldBase, s.baseSHA, subjects, c.Files))
		return
	}
	r, _ := s.lookup(m.bases[c.A].tree)
	s.addBrief(c.A, baseMovedBrief(a.wt.Label(), a.wt.Path, s.e.cfg.Base, oldBase, s.baseSHA, subjects, s.e.cfg.Check, r, s.e.cfg.CheckTimeout))
}

// pairResult is the check that decided a pair: attribution's, or the
// all-in check's.
func (s *scheduler) pairResult(m *matrix, k pairKey) checkResult {
	if ar, ok := s.attrs[attrPrefix+m.allIn.tree]; ok {
		if v, ok := ar.pairs[k]; ok {
			return v.result
		}
	}
	r, _ := s.lookup(m.allIn.tree)
	return r
}

// recentCommits lists up to 3 subjects of the commits agent id made since
// it branched from base.
func (s *scheduler) recentCommits(ctx context.Context, id string) []string {
	head := s.agents[id].wt.Head
	if head == "" {
		return nil
	}
	mb, err := s.e.repo.MergeBase(ctx, s.baseSHA, head)
	if err != nil {
		return nil
	}
	subjects, err := s.e.repo.LogSubjects(ctx, mb, head, 3, false)
	if err != nil {
		return nil
	}
	return subjects
}

// addBrief records a brief for worktree id, numbering it after every brief
// so far, including those found at startup.
func (s *scheduler) addBrief(id, text string) {
	s.briefSeq++
	s.briefs = append(s.briefs, state.Brief{Seq: s.briefSeq, Worktree: id, CreatedAt: now(), Text: text})
	if n := len(s.briefs); n > state.MaxBriefs {
		s.briefs = slices.Clone(s.briefs[n-state.MaxBriefs:])
	}
	s.e.log.Info("brief", "worktree", id, "seq", s.briefSeq)
}
