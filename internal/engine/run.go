package engine

import "context"

// Tick runs one synchronous cycle to quiescence: it discovers the agents,
// snapshots each one at once, merges and writes the state file. Tests and
// watch --once use it.
func (e *Engine) Tick(ctx context.Context) error {
	s := e.newScheduler()
	if err := s.discover(ctx, nil); err != nil {
		return err
	}
	s.snapshotNow(ctx)
	s.plans++
	m := s.buildMatrix(ctx)
	err := s.publish(s.buildState(ctx, m))
	s.pruneCaches()
	return err
}
