// Package engine watches agent worktrees, merges their snapshots, schedules
// checks in lanes, attributes failures, writes briefs and lands branches.
//
// One scheduler goroutine owns all engine state. Watchers and check workers
// send it messages; nothing else mutates engine state.
package engine

import (
	"log/slog"
	"sync"

	"github.com/nahoomg/crosscheck/internal/config"
	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/lane"
	"github.com/nahoomg/crosscheck/internal/state"
)

// Engine runs Crosscheck for one repository.
type Engine struct {
	cfg      config.Config
	repo     *gitx.Repo
	store    *state.Store
	runner   lane.Runner
	log      *slog.Logger
	git      Fingerprinter // the repository; tests replace it
	lanesDir string

	subMu sync.Mutex
	subs  []chan state.State
	last  *state.State // the latest state written, for new subscribers

	rechecks chan []string // agent IDs to recheck, read by Run
}

// New returns an engine. It does nothing until Run or Tick is called.
func New(cfg config.Config, repo *gitx.Repo, store *state.Store, runner lane.Runner, log *slog.Logger) *Engine {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Engine{
		cfg:      cfg,
		repo:     repo,
		store:    store,
		runner:   runner,
		log:      log,
		git:      repo,
		lanesDir: lane.Dir(repo),
		rechecks: make(chan []string, 16),
	}
}

// Recheck asks a running engine to snapshot these agents again and re-run
// every check that involves them, even when nothing changed. It never
// blocks; a request made while many are pending is dropped.
func (e *Engine) Recheck(ids ...string) {
	select {
	case e.rechecks <- ids:
	default:
		e.log.Warn("recheck dropped: too many pending", "ids", ids)
	}
}

// Subscribe returns a channel that receives a copy of the state after each
// write, starting with the latest state if one was written already. A slow
// subscriber skips to the newest state; it never stalls the engine.
func (e *Engine) Subscribe() <-chan state.State {
	ch := make(chan state.State, 1)
	e.subMu.Lock()
	e.subs = append(e.subs, ch)
	if e.last != nil {
		ch <- *e.last
	}
	e.subMu.Unlock()
	return ch
}

// notify offers st to every subscriber, replacing a state it hasn't read.
func (e *Engine) notify(st state.State) {
	e.subMu.Lock()
	defer e.subMu.Unlock()
	e.last = &st
	for _, ch := range e.subs {
		select {
		case <-ch:
		default:
		}
		select {
		case ch <- st:
		default:
		}
	}
}
