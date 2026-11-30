package engine

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/state"
)

// attrPrefix marks attribution job keys, which are otherwise tree SHAs.
const attrPrefix = "attr:"

// Summaries of pairs attribution leaves unknown (SPEC §6.6).
const (
	summaryNeedsThree = "fails only when 3 or more branches are merged"
	summaryBudget     = "attribution budget exhausted"
)

// attrJob is everything attribution needs, copied from the scheduler so the
// worker shares no state with it.
type attrJob struct {
	base      string
	baseName  string
	members   []string // all-in members, in path order
	snaps     map[string]string
	labels    map[string]string
	baseFails map[string]bool // members whose base cell fails
	allIn     checkResult     // the failing all-in check
	budget    int             // check runs allowed
	known     map[string]checkResult
}

// verdict is attribution's result for one pair.
type verdict struct {
	kind    string
	result  checkResult // the check that decided it, for clean and check_fail
	summary string      // why, for unknown
}

// attrResult is the outcome of attributing one all-in failure.
type attrResult struct {
	members []string // the all-in members it attributed
	pairs   map[pairKey]verdict
	checks  map[string]checkResult // new results by tree, for the memo
	runs    int                    // check runs it made
}

// attribute finds the pairs behind an all-in failure (SPEC §6.6). It
// assumes that if a set of branches passes, every subset passes too.
func (e *Engine) attribute(ctx context.Context, laneName string, a *attrJob) (attrResult, error) {
	res := attrResult{members: a.members, pairs: map[pairKey]verdict{}, checks: map[string]checkResult{}}
	exhausted := false
	// check returns the result for base merged with set, running the check
	// only when no result is known. ok is false when the set's merge
	// conflicts or the budget is spent.
	check := func(set []string) (r checkResult, ok bool, err error) {
		tree, commit, clean, err := e.mergeSet(ctx, a.base, set, a.snaps)
		if err != nil || !clean {
			return checkResult{}, false, err
		}
		if r, ok := res.checks[tree]; ok {
			return r, true, nil
		}
		if r, ok := a.known[tree]; ok && r.usable() {
			return r, true, nil
		}
		if res.runs >= a.budget {
			exhausted = true
			return checkResult{}, false, nil
		}
		r, runs := e.runCheck(ctx, laneName, commit)
		res.runs += runs
		if err := ctx.Err(); err != nil {
			return checkResult{}, false, err
		}
		r.members = set
		res.checks[tree] = r
		return r, true, nil
	}
	pairsOf := func(ids []string) []pairKey {
		var ks []pairKey
		for i, x := range ids {
			for _, y := range ids[i+1:] {
				ks = append(ks, pairKey{x, y})
			}
		}
		return ks
	}

	// 1. Members whose own work fails against base are left out, and their
	// pairs aren't attributed: the diagonal already shows the breakage.
	var p []string
	for _, id := range a.members {
		if !a.baseFails[id] {
			p = append(p, id)
		}
	}
	for _, k := range pairsOf(a.members) {
		if broken := cmp.Or(brokenOf(a, k.a), brokenOf(a, k.b)); broken != "" {
			res.pairs[k] = verdict{
				kind:    state.KindUnknown,
				summary: fmt.Sprintf("not attributed: %s fails against %s on its own", a.labels[broken], a.baseName),
			}
		}
	}
	// 2.
	if len(p) < 2 {
		return res, nil
	}
	setAll := func(kind string, r checkResult, summary string) {
		for _, k := range pairsOf(p) {
			res.pairs[k] = verdict{kind: kind, result: r, summary: summary}
		}
	}
	// 3. If the others pass together, the failure came from those left out.
	failing := a.allIn
	if len(p) < len(a.members) {
		r, ok, err := check(p)
		switch {
		case err != nil:
			return res, err
		case !ok && exhausted:
			setAll(state.KindUnknown, checkResult{}, summaryBudget)
			return res, nil
		case !ok:
			setAll(state.KindUnknown, checkResult{}, "not attributed: these branches don't merge cleanly without the others")
			return res, nil
		case r.passed:
			setAll(state.KindClean, r, "")
			return res, nil
		}
		failing = r
	}
	// 4. Two members that fail together are the failing pair.
	if len(p) == 2 {
		res.pairs[pairKey{p[0], p[1]}] = verdict{kind: state.KindCheckFail, result: failing}
		return res, nil
	}
	// 5. Leave one out: if the rest passes, the one left out is implicated,
	// and every pair in the rest is clean.
	implicated := map[string]bool{}
	cleared := map[pairKey]bool{}
	for _, id := range p {
		rest := slices.DeleteFunc(slices.Clone(p), func(x string) bool { return x == id })
		r, ok, err := check(rest)
		if err != nil {
			return res, err
		}
		if exhausted {
			break
		}
		if ok && r.passed {
			implicated[id] = true
			for _, k := range pairsOf(rest) {
				if !cleared[k] {
					res.pairs[k] = verdict{kind: state.KindClean, result: r}
					cleared[k] = true
				}
			}
		}
	}
	// 6. Check the remaining pairs, most suspicious first.
	var todo []pairKey
	for _, k := range pairsOf(p) {
		if !cleared[k] {
			todo = append(todo, k)
		}
	}
	suspicion := func(k pairKey) int {
		n := 0
		if implicated[k.a] {
			n++
		}
		if implicated[k.b] {
			n++
		}
		return n
	}
	slices.SortStableFunc(todo, func(x, y pairKey) int { return cmp.Compare(suspicion(y), suspicion(x)) })
	anyFailed := false
	var passedAlone []pairKey
	for _, k := range todo {
		if exhausted {
			break
		}
		r, ok, err := check([]string{k.a, k.b})
		if err != nil {
			return res, err
		}
		switch {
		case exhausted:
		case !ok:
			res.pairs[k] = verdict{kind: state.KindUnknown, summary: "not attributed: this pair doesn't merge cleanly on its own"}
		case r.passed:
			res.pairs[k] = verdict{kind: state.KindClean, result: r}
			passedAlone = append(passedAlone, k)
		default:
			res.pairs[k] = verdict{kind: state.KindCheckFail, result: r}
			anyFailed = true
		}
	}
	// 7 and 8. Pairs never decided stay unknown. When no pair fails and the
	// budget lasted, the pairs no passing set cleared are part of a failure
	// that needs three or more branches.
	for _, k := range todo {
		if _, ok := res.pairs[k]; !ok {
			summary := summaryNeedsThree
			if exhausted {
				summary = summaryBudget
			}
			res.pairs[k] = verdict{kind: state.KindUnknown, summary: summary}
		}
	}
	if !anyFailed && !exhausted {
		for _, k := range passedAlone {
			res.pairs[k] = verdict{kind: state.KindUnknown, summary: summaryNeedsThree}
		}
	}
	return res, nil
}

func brokenOf(a *attrJob, id string) string {
	if a.baseFails[id] {
		return id
	}
	return ""
}

// mergeSet merges base with the snapshots of set, in order, and commits the
// result. clean is false when the merge conflicts. Workers call it, so it
// uses the repository directly rather than the scheduler's caches.
func (e *Engine) mergeSet(ctx context.Context, base string, set []string, snaps map[string]string) (tree, commit string, clean bool, err error) {
	commit = base
	for _, id := range set {
		var res gitx.MergeResult
		res, err = e.repo.MergeTree(ctx, commit, snaps[id])
		if err != nil || !res.Clean {
			return "", "", false, err
		}
		parents := []string{commit, snaps[id]}
		if commit == snaps[id] {
			parents = parents[:1]
		}
		commit, err = e.repo.CommitTree(ctx, res.Tree, parents, "crosscheck merge")
		if err != nil {
			return "", "", false, err
		}
		tree = res.Tree
	}
	return tree, commit, tree != "", nil
}
