package engine

import (
	"context"
	"sync"
	"time"
)

// Tick runs one synchronous cycle to quiescence: it discovers the agents,
// snapshots each one at once, runs every needed check to completion and
// writes the state file. Tests and watch --once use it.
func (e *Engine) Tick(ctx context.Context) error {
	s := e.newScheduler()
	s.loadPrevious()
	if err := s.discover(ctx, nil); err != nil {
		return err
	}
	s.snapshotNow(ctx)
	for {
		// Planning with a cancelled context would record every git call as
		// failed; stop instead, without writing.
		if ctx.Err() != nil {
			s.stopJobs()
			return ctx.Err()
		}
		m := s.plan(ctx)
		if len(s.jobs) == 0 {
			err := s.publish(s.buildState(ctx, m))
			s.pruneCaches()
			return err
		}
		select {
		case d := <-s.results:
			s.handleDone(d)
		case <-ctx.Done():
			s.stopJobs()
			return ctx.Err()
		}
	}
}

// Run watches until ctx ends. Watchers snapshot agents when they go quiet;
// after every change the scheduler re-merges, starts checks and writes the
// state file.
func (e *Engine) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := e.newScheduler()
	s.loadPrevious()
	var watchers sync.WaitGroup
	start := func(a *agent) {
		wctx, stop := context.WithCancel(ctx)
		a.stop, a.force = stop, make(chan struct{}, 1)
		w := &watcher{
			wt: a.wt, token: a.token, git: e.git,
			poll: e.cfg.Poll, debounce: e.cfg.Debounce,
			events: s.events, force: a.force,
		}
		watchers.Go(func() { w.run(wctx) })
	}
	discover := func() {
		if err := s.discover(ctx, start); err != nil && err.Error() != s.lastDiscoverErr {
			s.addError(err.Error())
			s.lastDiscoverErr = err.Error()
		} else if err == nil {
			s.lastDiscoverErr = ""
		}
	}
	discover()
	ticker := time.NewTicker(e.cfg.Poll)
	defer ticker.Stop()
	for {
		if ctx.Err() == nil {
			m := s.plan(ctx)
			if err := s.publish(s.buildState(ctx, m)); err != nil {
				e.log.Error("writing the state file", "err", err)
			}
			s.pruneCaches()
		}
		select {
		case <-ctx.Done():
			s.stopJobs()
			cancel()
			watchers.Wait()
			return nil
		case ev := <-s.events:
			s.handleEvent(ev)
		case d := <-s.results:
			s.handleDone(d)
		case ids := <-e.rechecks:
			s.recheck(ids)
		case <-ticker.C:
			discover()
		}
	}
}
