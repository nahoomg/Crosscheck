package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/nahoomg/crosscheck/internal/gitx"
)

// matrix is the merge construction for one set of snapshots (SPEC §6.4).
type matrix struct {
	base   string
	agents []string             // IDs with a snapshot, in path order
	bases  map[string]baseMerge // each agent merged with base
	pairs  map[pairKey][]string // conflicted paths of pairs that conflict
	failed map[pairKey]string   // pairs whose merge couldn't be computed
	allIn  allIn
}

// pairKey names a pair of agents, first in path order.
type pairKey struct{ a, b string }

type baseMerge struct {
	conflicts []string // set when the agent conflicts with base
	tree      string   // the merged tree, when clean
	commit    string   // a commit of that tree, ready for checks
	err       error
}

// allIn is the merge of base with every agent that merges cleanly.
type allIn struct {
	members []string          // in path order
	left    map[string]string // agents left out, with the reason
	tree    string            // "" when there are no members
	commit  string
}

// cached is a memoized git result. Merges and commits are deterministic, so
// the same inputs always give the same answer.
type cached[T any] struct {
	val  T
	err  error
	used int // the plan that last used it, for pruning
}

// mergeTree is MergeTree through the scheduler's cache.
func (s *scheduler) mergeTree(ctx context.Context, ours, theirs string) (gitx.MergeResult, error) {
	k := ours + " " + theirs
	if c, ok := s.merges[k]; ok {
		c.used = s.plans
		return c.val, c.err
	}
	res, err := s.e.repo.MergeTree(ctx, ours, theirs)
	if ctx.Err() == nil {
		s.merges[k] = &cached[gitx.MergeResult]{val: res, err: err, used: s.plans}
	}
	return res, err
}

// commitTree is CommitTree through the scheduler's cache. A parent listed
// twice is dropped, since merging a commit with itself changes nothing.
func (s *scheduler) commitTree(ctx context.Context, tree string, parents ...string) (string, error) {
	if len(parents) == 2 && parents[0] == parents[1] {
		parents = parents[:1]
	}
	k := tree + " " + strings.Join(parents, " ")
	if c, ok := s.commits[k]; ok {
		c.used = s.plans
		return c.val, c.err
	}
	sha, err := s.e.repo.CommitTree(ctx, tree, parents, "crosscheck merge")
	if ctx.Err() == nil {
		s.commits[k] = &cached[string]{val: sha, err: err, used: s.plans}
	}
	return sha, err
}

// pruneCaches drops cache entries the last few plans didn't use.
func (s *scheduler) pruneCaches() {
	const keep = 3
	if len(s.merges)+len(s.commits)+len(s.behinds)+len(s.files) < 2000 {
		return
	}
	prune(s.merges, s.plans-keep)
	prune(s.commits, s.plans-keep)
	prune(s.behinds, s.plans-keep)
	prune(s.files, s.plans-keep)
}

func prune[T any](m map[string]*cached[T], before int) {
	for k, c := range m {
		if c.used < before {
			delete(m, k)
		}
	}
}

// buildMatrix merges every snapshot with base and with each other, and
// builds the all-in merge (SPEC §6.4).
func (s *scheduler) buildMatrix(ctx context.Context) *matrix {
	m := &matrix{
		base:   s.baseSHA,
		bases:  map[string]baseMerge{},
		pairs:  map[pairKey][]string{},
		failed: map[pairKey]string{},
		allIn:  allIn{left: map[string]string{}},
	}
	for _, id := range s.order {
		if s.agents[id].snapshot != "" {
			m.agents = append(m.agents, id)
		}
	}
	snap := func(id string) string { return s.agents[id].snapshot }

	for _, id := range m.agents {
		var bm baseMerge
		res, err := s.mergeTree(ctx, m.base, snap(id))
		switch {
		case err != nil:
			bm.err = err
		case !res.Clean:
			bm.conflicts = res.Conflicts
		default:
			bm.tree = res.Tree
			bm.commit, bm.err = s.commitTree(ctx, res.Tree, m.base, snap(id))
		}
		m.bases[id] = bm
	}
	for i, a := range m.agents {
		for _, b := range m.agents[i+1:] {
			res, err := s.mergeTree(ctx, snap(a), snap(b))
			switch {
			case err != nil:
				m.failed[pairKey{a, b}] = err.Error()
			case !res.Clean:
				m.pairs[pairKey{a, b}] = res.Conflicts
			}
		}
	}

	cur := m.base
	for _, id := range m.agents {
		if bm := m.bases[id]; bm.err != nil || len(bm.conflicts) > 0 {
			m.allIn.left[id] = "it conflicts with " + s.e.cfg.Base
			continue
		}
		if other := m.conflictsWithAny(id, m.allIn.members); other != "" {
			m.allIn.left[id] = "it conflicts with " + s.label(other)
			continue
		}
		res, err := s.mergeTree(ctx, cur, snap(id))
		if err != nil || !res.Clean {
			m.allIn.left[id] = "it conflicts with the merge of the others"
			continue
		}
		commit, err := s.commitTree(ctx, res.Tree, cur, snap(id))
		if err != nil {
			m.allIn.left[id] = fmt.Sprintf("merging it failed: %v", err)
			continue
		}
		cur, m.allIn.tree, m.allIn.commit = commit, res.Tree, commit
		m.allIn.members = append(m.allIn.members, id)
	}
	return m
}

// conflictsWithAny returns the first of others whose pair with id has a text
// conflict or couldn't be merged, or "".
func (m *matrix) conflictsWithAny(id string, others []string) string {
	for _, o := range others {
		k := m.key(id, o)
		if _, ok := m.pairs[k]; ok {
			return o
		}
		if _, ok := m.failed[k]; ok {
			return o
		}
	}
	return ""
}

// key orders a pair the way the matrix stores it: by path order.
func (m *matrix) key(a, b string) pairKey {
	for _, id := range m.agents {
		if id == a {
			return pairKey{a, b}
		}
		if id == b {
			return pairKey{b, a}
		}
	}
	return pairKey{a, b}
}

// inAllIn reports whether id is an all-in member.
func (m *matrix) inAllIn(id string) bool {
	for _, x := range m.allIn.members {
		if x == id {
			return true
		}
	}
	return false
}
