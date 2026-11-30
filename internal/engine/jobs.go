package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/nahoomg/crosscheck/internal/lane"
	"github.com/nahoomg/crosscheck/internal/state"
)

// failedResultTTL is how long a check that couldn't run is remembered
// before it's tried again.
const failedResultTTL = 30 * time.Second

// checkResult is the outcome of checking one tree.
type checkResult struct {
	passed   bool
	exitCode int
	timedOut bool
	flaky    bool
	output   string // ANSI stripped, at most 64 KiB
	at       time.Time
	failed   string   // set when the check couldn't run at all
	members  []string // the agents whose snapshots the checked tree holds
}

// usable reports whether the result can stand for its tree: a check that
// couldn't run is retried after a while.
func (r checkResult) usable() bool {
	return r.failed == "" || time.Since(r.at) < failedResultTTL
}

// jobKind orders jobs: lower runs first (SPEC §6.5).
type jobKind int

const (
	jobAllIn jobKind = iota
	jobBase
	jobSubset
)

// job is one check, or one attribution, waiting for or running in a lane.
type job struct {
	kind    jobKind
	key     string // the tree it checks, or attrPrefix and the all-in tree
	commit  string
	members []string
	attr    *attrJob // for attribution jobs
	seq     int      // queue order within a kind
	running bool
	lane    string
	cancel  context.CancelFunc
}

// jobDone is a worker's message to the scheduler.
type jobDone struct {
	job    *job
	result checkResult
	attr   *attrResult // for attribution jobs
	runs   int         // check runs made
	err    error       // set when the job was cancelled
}

// checkStatus is what the scheduler knows about checking a tree.
type checkStatus int

const (
	notChecked checkStatus = iota
	queued
	running
	checked
)

// lookup returns the status of checking tree, with the result once checked.
func (s *scheduler) lookup(tree string) (checkResult, checkStatus) {
	if r, ok := s.memo[tree]; ok && r.usable() {
		return r, checked
	}
	if j, ok := s.jobs[tree]; ok {
		if j.running {
			return checkResult{}, running
		}
		return checkResult{}, queued
	}
	return checkResult{}, notChecked
}

// plan rebuilds the merges, decides which checks are needed, cancels the
// ones no longer needed and starts what fits in the free lanes.
func (s *scheduler) plan(ctx context.Context) *matrix {
	s.plans++
	m := s.buildMatrix(ctx)
	wanted := map[string]bool{}
	want := func(j *job) {
		wanted[j.key] = true
		if _, st := s.lookup(j.key); st == checked {
			return
		}
		if old, ok := s.jobs[j.key]; ok {
			if j.kind < old.kind && !old.running {
				old.kind = j.kind
			}
			return
		}
		s.seq++
		j.seq = s.seq
		s.jobs[j.key] = j
	}
	if m.allIn.tree != "" {
		want(&job{kind: jobAllIn, key: m.allIn.tree, commit: m.allIn.commit, members: m.allIn.members})
	}
	for _, id := range m.agents {
		if bm := m.bases[id]; bm.tree != "" && bm.commit != "" {
			want(&job{kind: jobBase, key: bm.tree, commit: bm.commit, members: []string{id}})
		}
	}
	if s.allInFailed(m) {
		key := attrPrefix + m.allIn.tree
		wanted[key] = true
		_, done := s.attrs[key]
		_, queued := s.jobs[key]
		if !done && !queued {
			if a := s.attribution(m); a != nil {
				want(&job{kind: jobSubset, key: key, members: m.allIn.members, attr: a})
			}
		}
	}
	// A job whose tree no longer matches the snapshots or base is stale: an
	// agent moved to a new generation or base moved. Cancel it; its result
	// is discarded when it arrives.
	for k, j := range s.jobs {
		if !wanted[k] {
			if j.running {
				j.cancel()
			}
			delete(s.jobs, k)
		}
	}
	s.dispatch(ctx)
	return m
}

// dispatch starts queued jobs in free lanes, highest priority first.
func (s *scheduler) dispatch(ctx context.Context) {
	if len(s.freeLanes) == 0 {
		return
	}
	var waiting []*job
	for _, j := range s.jobs {
		if !j.running {
			waiting = append(waiting, j)
		}
	}
	slices.SortFunc(waiting, func(a, b *job) int {
		return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.seq, b.seq))
	})
	for _, j := range waiting {
		if len(s.freeLanes) == 0 {
			return
		}
		j.lane, s.freeLanes = s.freeLanes[0], s.freeLanes[1:]
		jctx, cancel := context.WithCancel(ctx)
		j.running, j.cancel = true, cancel
		s.busy++
		go func() {
			defer cancel()
			s.results <- s.e.execute(jctx, j)
		}()
	}
}

// execute runs one job in its lane. It only reads the engine's immutable
// fields, so workers can run it concurrently.
func (e *Engine) execute(ctx context.Context, j *job) jobDone {
	if j.attr != nil {
		res, err := e.attribute(ctx, j.lane, j.attr)
		if ctx.Err() != nil {
			return jobDone{job: j, runs: res.runs, err: ctx.Err()}
		}
		if err != nil {
			return jobDone{job: j, runs: res.runs, result: checkResult{failed: err.Error(), at: time.Now()}}
		}
		return jobDone{job: j, attr: &res, runs: res.runs}
	}
	r, runs := e.runCheck(ctx, j.lane, j.commit)
	if ctx.Err() != nil {
		return jobDone{job: j, runs: runs, err: ctx.Err()}
	}
	return jobDone{job: j, result: r, runs: runs}
}

// runCheck runs the check on commit in a lane and returns its result and
// the number of check runs made. With flaky_retry, a failing check runs once
// more at once, and a pass then counts as a flaky pass (SPEC §6.5).
func (e *Engine) runCheck(ctx context.Context, laneName, commit string) (checkResult, int) {
	r := e.runOnce(ctx, laneName, commit)
	if r.passed || r.failed != "" || r.timedOut || !e.cfg.FlakyRetry || ctx.Err() != nil {
		return r, 1
	}
	again := e.runOnce(ctx, laneName, commit)
	again.flaky = again.passed
	return again, 2
}

func (e *Engine) runOnce(ctx context.Context, laneName, commit string) checkResult {
	res, err := e.runner.Run(ctx, laneName, commit)
	r := checkResult{passed: res.Passed, exitCode: res.ExitCode, timedOut: res.TimedOut, output: res.Output, at: time.Now()}
	switch {
	case errors.Is(err, lane.ErrTimeout):
		r.passed, r.timedOut = false, true
	case err != nil:
		r.passed, r.failed = false, err.Error()
	}
	return r
}

// handleDone frees the job's lane and records its result, unless the job
// was cancelled or replaced meanwhile.
func (s *scheduler) handleDone(d jobDone) {
	s.busy--
	s.freeLanes = append(s.freeLanes, d.job.lane)
	slices.Sort(s.freeLanes)
	s.runsSinceFail += d.runs
	if s.jobs[d.job.key] != d.job || d.err != nil {
		return
	}
	delete(s.jobs, d.job.key)
	if d.result.failed != "" {
		s.addError("could not run the check: " + d.result.failed)
	}
	if d.attr != nil {
		s.attrs[d.job.key] = *d.attr
		for tree, r := range d.attr.checks {
			s.memo[tree] = r
		}
		return
	}
	if d.job.attr == nil {
		d.result.members = d.job.members
		s.memo[d.job.key] = d.result
	}
}

// allInFailed reports whether the current all-in merge was checked and
// failed (rather than couldn't be checked).
func (s *scheduler) allInFailed(m *matrix) bool {
	if m.allIn.tree == "" {
		return false
	}
	r, status := s.lookup(m.allIn.tree)
	return status == checked && !r.passed && r.failed == ""
}

// attribution returns the input for attributing the current all-in failure,
// or nil when there's no failure to attribute yet: the all-in check must
// have failed, and every member's base cell must be known (SPEC §6.6 step 1).
func (s *scheduler) attribution(m *matrix) *attrJob {
	r, _ := s.lookup(m.allIn.tree)
	if s.failTree != m.allIn.tree {
		// A new failure: the budget counts check runs from here on.
		s.failTree, s.runsSinceFail = m.allIn.tree, 0
	}
	a := &attrJob{
		base: m.base, baseName: s.e.cfg.Base, members: m.allIn.members, allIn: r,
		snaps: map[string]string{}, labels: map[string]string{}, baseFails: map[string]bool{},
		budget: max(0, s.e.cfg.MaxAttributionChecks-s.runsSinceFail),
		known:  maps.Clone(s.memo),
	}
	for _, id := range m.allIn.members {
		br, st := s.lookup(m.bases[id].tree)
		if st != checked {
			return nil
		}
		a.snaps[id], a.labels[id], a.baseFails[id] = s.agents[id].snapshot, s.label(id), !br.passed
	}
	return a
}

// stopJobs cancels every job and waits for running ones to report back, so
// no check process outlives the engine.
func (s *scheduler) stopJobs() {
	for k, j := range s.jobs {
		if j.running {
			j.cancel()
		}
		delete(s.jobs, k)
	}
	for s.busy > 0 {
		s.handleDone(<-s.results)
	}
}

// laneNames returns the pool lane names "1" to "n".
func laneNames(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = strconv.Itoa(i + 1)
	}
	return names
}

// summary describes a check result (SPEC §4.6): the check, cut to 60
// characters, then "passed", "exited N" or "timed out after D".
func (s *scheduler) summary(r checkResult) string {
	cmd := state.Truncate(s.e.cfg.Check, 60)
	switch {
	case r.failed != "":
		return "could not run the check: " + state.Truncate(r.failed, 200)
	case r.timedOut:
		return cmd + " timed out after " + s.e.cfg.CheckTimeout.String()
	case r.passed:
		return cmd + " passed"
	default:
		return fmt.Sprintf("%s exited %d", cmd, r.exitCode)
	}
}

// outputTail is the part of a result's output a cell keeps.
func outputTail(r checkResult) string {
	return state.Tail(state.Sanitize(r.output), state.MaxOutputTail)
}
