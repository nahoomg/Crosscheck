package engine

import (
	"context"
	"time"

	"github.com/nahoomg/crosscheck/internal/gitx"
)

// Fingerprinter is the part of git a watcher uses: it fingerprints a
// worktree and snapshots it. *gitx.Repo implements it; tests fake it.
type Fingerprinter interface {
	Fingerprint(ctx context.Context, wt string) (string, error)
	Snapshot(ctx context.Context, wt gitx.Worktree, msg string) (string, error)
}

type eventKind int

const (
	evEditing  eventKind = iota // the worktree changed since the last poll
	evQuiet                     // it settled back to its last snapshot
	evSnapshot                  // a snapshot was taken while nothing changed
	evError                     // fingerprinting or snapshotting failed
)

// event is a watcher's message to the scheduler.
type event struct {
	kind     eventKind
	id       string // worktree ID
	token    int    // identifies the watcher, so a replaced one's events are ignored
	snapshot string // for evSnapshot
	err      error  // for evError
}

// watcher polls one agent worktree (SPEC §6.2) and snapshots it once it has
// been unchanged for the debounce time (SPEC §6.3).
type watcher struct {
	wt       gitx.Worktree
	token    int
	git      Fingerprinter
	poll     time.Duration
	debounce time.Duration
	events   chan<- event
	force    chan struct{} // snapshot at the next poll, quiet or not (Recheck)
}

func (w *watcher) run(ctx context.Context) {
	ticker := time.NewTicker(w.poll)
	defer ticker.Stop()
	var (
		last       string    // fingerprint at the previous poll
		lastChange time.Time // when the fingerprint last changed
		snapped    string    // fingerprint at the last kept snapshot
		editing    bool      // a change was seen since the last snapshot
		forced     bool      // a recheck asked for a snapshot now
		fpFailing  bool      // fingerprinting failed at the previous poll
		snapFailed bool      // the previous snapshot attempt failed
	)
	changed := func(fp string, at time.Time) {
		if !editing {
			editing = true
			w.send(ctx, event{kind: evEditing})
		}
		last, lastChange = fp, at
	}
	for {
		fp, err := w.git.Fingerprint(ctx, w.wt.Path)
		now := time.Now()
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			if !fpFailing {
				w.send(ctx, event{kind: evError, err: err})
			}
			fpFailing = true
		case last == "":
			// First look: start the quiet timer without calling it an edit.
			last, lastChange, fpFailing = fp, now, false
		case fp != last:
			changed(fp, now)
			fpFailing = false
		default:
			fpFailing = false
		}
		quiet := err == nil && now.Sub(lastChange) >= w.debounce
		switch {
		case err == nil && (forced || (fp != snapped && quiet)):
			forced = false
			ok, after, serr := w.snapshot(ctx, fp)
			switch {
			case ok:
				snapped, editing, snapFailed = fp, false, false
			case serr != nil:
				// Wait a full quiet period before trying again, and report a
				// streak of failures once.
				lastChange = time.Now()
				if !snapFailed && ctx.Err() == nil {
					w.send(ctx, event{kind: evError, err: serr})
				}
				snapFailed = true
			default:
				// Files changed while the snapshot was taken (AC1.3): discard it
				// and retry after the next quiet period.
				changed(after, time.Now())
			}
		case editing && quiet && fp == snapped:
			editing = false
			w.send(ctx, event{kind: evQuiet})
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-w.force:
			forced = true
		}
	}
}

// snapshot snapshots the worktree, whose fingerprint was before, and keeps
// the result only if the fingerprint is the same afterwards. It returns
// whether the snapshot was kept and the fingerprint afterwards.
func (w *watcher) snapshot(ctx context.Context, before string) (kept bool, after string, err error) {
	sha, err := w.git.Snapshot(ctx, w.wt, "crosscheck snapshot "+w.wt.Label())
	if err != nil {
		return false, before, err
	}
	after, err = w.git.Fingerprint(ctx, w.wt.Path)
	if err != nil {
		return false, before, err
	}
	if after != before {
		return false, after, nil
	}
	w.send(ctx, event{kind: evSnapshot, snapshot: sha})
	return true, after, nil
}

func (w *watcher) send(ctx context.Context, ev event) {
	ev.id, ev.token = w.wt.ID, w.token
	select {
	case w.events <- ev:
	case <-ctx.Done():
	}
}
