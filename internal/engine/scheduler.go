package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/lane"
	"github.com/nahoomg/crosscheck/internal/state"
)

// agent is the scheduler's view of one agent worktree.
type agent struct {
	wt       gitx.Worktree
	snapshot string // the latest kept snapshot; "" until the first
	gen      int    // bumps whenever the snapshot changes
	editing  bool
	token    int                // identifies its current watcher
	stop     context.CancelFunc // stops its watcher; nil without one
	force    chan struct{}      // asks its watcher to snapshot now; nil without one
}

// scheduler holds all engine state. Only the goroutine running Run or Tick
// calls its methods.
type scheduler struct {
	e       *Engine
	baseSHA string
	agents  map[string]*agent
	order   []string // agent IDs sorted by worktree path
	events  chan event
	tokens  int
	errs    []state.Error

	// Caches of deterministic git results, keyed by the commits involved.
	plans   int // counts plans, for pruning the caches
	merges  map[string]*cached[gitx.MergeResult]
	commits map[string]*cached[string]
	behinds map[string]*cached[bool]
	files   map[string]*cached[[]string]

	published *state.State           // the last state written
	cells     map[pairKey]state.Cell // the last cells built, for stable timestamps

	memo      map[string]checkResult // check results by tree
	jobs      map[string]*job        // queued and running jobs by tree
	seq       int                    // orders jobs within a priority
	freeLanes []string
	busy      int // running jobs that haven't reported back
	results   chan jobDone

	lastDiscoverErr string // so a persistent discovery error is reported once

	prev   *state.State  // the state found at startup (SPEC §5.4)
	briefs []state.Brief // carried over from prev, then appended to

	attrs         map[string]attrResult // attribution results by job key
	failTree      string                // the all-in tree whose failure the budget counts from
	runsSinceFail int                   // check runs since that failure

	defs     map[pairKey]definitive // each cell's last decided kind
	briefSeq int                    // the last brief seq used
}

func (e *Engine) newScheduler() *scheduler {
	return &scheduler{
		e:       e,
		agents:  map[string]*agent{},
		events:  make(chan event, 64),
		merges:  map[string]*cached[gitx.MergeResult]{},
		commits: map[string]*cached[string]{},
		behinds: map[string]*cached[bool]{},
		files:   map[string]*cached[[]string]{},
		cells:   map[pairKey]state.Cell{},
		memo:    map[string]checkResult{},
		jobs:    map[string]*job{},
		attrs:   map[string]attrResult{},
		defs:    map[pairKey]definitive{},
		// Workers never block on send, even while the scheduler stops.
		freeLanes: laneNames(e.cfg.Lanes),
		results:   make(chan jobDone, lane.MaxLanes),
	}
}

// loadPrevious reads the state file left by an earlier run, so its briefs
// survive and later cycles are judged against it (SPEC §5.4). A missing or
// unreadable file, or another version, starts afresh.
func (s *scheduler) loadPrevious() {
	st, err := s.e.store.Read()
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.e.log.Warn("ignoring the previous state file", "err", err)
		}
		return
	}
	s.prev = &st
	s.briefs = slices.Clone(st.Briefs)
	for _, c := range st.Cells {
		s.cells[pairKey{c.A, c.B}] = c
	}
	s.seedDefinitives(st)
}

// recheck forgets every result involving the given agents and asks their
// watchers to snapshot again, so their checks run anew (Engine.Recheck).
func (s *scheduler) recheck(ids []string) {
	set := map[string]bool{}
	for _, id := range ids {
		if _, ok := s.agents[id]; ok {
			set[id] = true
		}
	}
	if len(set) == 0 {
		return
	}
	involves := func(members []string) bool {
		return slices.ContainsFunc(members, func(m string) bool { return set[m] })
	}
	for tree, r := range s.memo {
		if involves(r.members) {
			delete(s.memo, tree)
		}
	}
	for key, ar := range s.attrs {
		if involves(ar.members) {
			delete(s.attrs, key)
		}
	}
	s.failTree = "" // the attribution budget starts over
	for id := range set {
		if f := s.agents[id].force; f != nil {
			select {
			case f <- struct{}{}:
			default: // a snapshot is already requested
			}
		}
	}
}

// label names an agent for people.
func (s *scheduler) label(id string) string {
	if a, ok := s.agents[id]; ok {
		return a.wt.Label()
	}
	return id
}

// discover refreshes the base tip and the list of agents (SPEC §6.1). start,
// when not nil, is called for each newly found agent; agents that are gone
// have their watchers stopped.
func (s *scheduler) discover(ctx context.Context, start func(*agent)) error {
	base, err := s.e.repo.RevParse(ctx, "refs/heads/"+s.e.cfg.Base)
	if err != nil {
		return fmt.Errorf("reading base branch %q: %w", s.e.cfg.Base, err)
	}
	s.baseSHA = base
	wts, err := s.e.repo.Worktrees(ctx)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, w := range gitx.Agents(wts, s.e.lanesDir, s.e.cfg.Base) {
		seen[w.ID] = true
		if a, ok := s.agents[w.ID]; ok {
			a.wt = w
			continue
		}
		s.tokens++
		a := &agent{wt: w, token: s.tokens}
		s.agents[w.ID] = a
		if start != nil {
			start(a)
		}
	}
	for id, a := range s.agents {
		if !seen[id] {
			if a.stop != nil {
				a.stop()
			}
			delete(s.agents, id)
		}
	}
	s.order = s.order[:0]
	for id := range s.agents {
		s.order = append(s.order, id)
	}
	slices.SortFunc(s.order, func(a, b string) int {
		return strings.Compare(s.agents[a].wt.Path, s.agents[b].wt.Path)
	})
	return nil
}

// handleEvent applies a watcher's message. A new snapshot bumps the agent's
// generation; the same snapshot again changes nothing.
func (s *scheduler) handleEvent(ev event) {
	a, ok := s.agents[ev.id]
	if !ok || a.token != ev.token {
		return // the agent is gone, or this is a replaced watcher
	}
	switch ev.kind {
	case evEditing:
		a.editing = true
	case evQuiet:
		a.editing = false
	case evSnapshot:
		a.editing = false
		if ev.snapshot != a.snapshot {
			a.snapshot = ev.snapshot
			a.gen++
		}
	case evError:
		s.addError(fmt.Sprintf("%s: %v", a.wt.Label(), ev.err))
	}
}

// snapshotNow snapshots every agent immediately, without waiting for quiet
// (watch --once).
func (s *scheduler) snapshotNow(ctx context.Context) {
	for _, id := range s.order {
		a := s.agents[id]
		sha, err := s.snapshotStable(ctx, a)
		if err != nil {
			s.addError(fmt.Sprintf("%s: %v", a.wt.Label(), err))
			continue
		}
		s.handleEvent(event{kind: evSnapshot, id: id, token: a.token, snapshot: sha})
	}
}

// snapshotStable snapshots a worktree and retries a few times when its files
// change meanwhile (SPEC §6.3 step 5). If they never settle, the last
// snapshot is used.
func (s *scheduler) snapshotStable(ctx context.Context, a *agent) (string, error) {
	const tries = 3
	var sha string
	for range tries {
		before, err := s.e.git.Fingerprint(ctx, a.wt.Path)
		if err != nil {
			return "", err
		}
		sha, err = s.e.git.Snapshot(ctx, a.wt, "crosscheck snapshot "+a.wt.Label())
		if err != nil {
			return "", err
		}
		after, err := s.e.git.Fingerprint(ctx, a.wt.Path)
		if err != nil {
			return "", err
		}
		if after == before {
			return sha, nil
		}
	}
	s.addError(fmt.Sprintf("%s: files kept changing during snapshots; using the latest", a.wt.Label()))
	return sha, nil
}

// addError records a problem for the state file and the log.
func (s *scheduler) addError(msg string) {
	s.e.log.Warn(msg)
	s.errs = append(s.errs, state.Error{At: now(), Message: msg})
	if n := len(s.errs); n > state.MaxErrors {
		s.errs = slices.Clone(s.errs[n-state.MaxErrors:])
	}
}

// now is the timestamp format of the state file: UTC, whole seconds.
func now() time.Time { return time.Now().UTC().Truncate(time.Second) }
