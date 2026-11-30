package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nahoomg/crosscheck/internal/gitx"
)

// fakeGit is a Fingerprinter whose fingerprint is computed from the bubble's
// fake clock, so tests can script how a worktree changes over time.
type fakeGit struct {
	mu        sync.Mutex
	start     time.Time
	at        func(elapsed time.Duration) string // fingerprint at a moment
	duringSnp func()                             // runs inside Snapshot, before it returns
	snapTimes []time.Duration
	failSnap  error
}

func (f *fakeGit) Fingerprint(context.Context, string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.at(time.Since(f.start)), nil
}

func (f *fakeGit) Snapshot(context.Context, gitx.Worktree, string) (string, error) {
	f.mu.Lock()
	f.snapTimes = append(f.snapTimes, time.Since(f.start))
	during, fail, n := f.duringSnp, f.failSnap, len(f.snapTimes)
	f.mu.Unlock()
	time.Sleep(100 * time.Millisecond) // snapshots take time
	if during != nil {
		during()
	}
	if fail != nil {
		return "", fail
	}
	return fmt.Sprintf("snap%d", n), nil
}

func (f *fakeGit) snaps() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration(nil), f.snapTimes...)
}

// watch runs a watcher for the given time and returns the events it sent.
func watch(t *testing.T, f *fakeGit, debounce, poll, runFor time.Duration) []event {
	t.Helper()
	events := make(chan event, 100)
	ctx, cancel := context.WithCancel(context.Background())
	w := &watcher{
		wt:  gitx.Worktree{ID: "a1b2c3d4", Path: "/w/feat-a", Branch: "feat-a"},
		git: f, poll: poll, debounce: debounce, events: events, force: make(chan struct{}),
	}
	done := make(chan struct{})
	go func() { w.run(ctx); close(done) }()
	time.Sleep(runFor)
	cancel()
	<-done
	close(events)
	var got []event
	for ev := range events {
		got = append(got, ev)
	}
	return got
}

func kinds(evs []event) []eventKind {
	k := make([]eventKind, len(evs))
	for i, ev := range evs {
		k[i] = ev.kind
	}
	return k
}

func TestAC1_2_DebounceWaitsForQuiet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Files change every 500 ms until 4 s, then stay put.
		f := &fakeGit{start: time.Now(), at: func(d time.Duration) string {
			if d >= 4*time.Second {
				return "final"
			}
			return fmt.Sprintf("v%d", d/(500*time.Millisecond))
		}}
		evs := watch(t, f, 2*time.Second, 250*time.Millisecond, 10*time.Second)
		snaps := f.snaps()
		if len(snaps) != 1 {
			t.Fatalf("snapshots at %v, want exactly one", snaps)
		}
		// The last change is seen at the first poll after 4 s; quiet comes 2 s later.
		if snaps[0] < 6*time.Second {
			t.Fatalf("snapshot at %v, before 2 s passed without a change", snaps[0])
		}
		if snaps[0] > 6*time.Second+250*time.Millisecond {
			t.Fatalf("snapshot at %v, more than a poll after quiet", snaps[0])
		}
		if want := []eventKind{evEditing, evSnapshot}; fmt.Sprint(kinds(evs)) != fmt.Sprint(want) {
			t.Fatalf("events %v, want %v", kinds(evs), want)
		}
	})
}

func TestAC1_3_SnapshotRetriedWhenFilesChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		fp := "before"
		f := &fakeGit{start: time.Now(), at: func(time.Duration) string {
			mu.Lock()
			defer mu.Unlock()
			return fp
		}}
		f.duringSnp = func() {
			// The first snapshot races an edit; later ones don't.
			mu.Lock()
			defer mu.Unlock()
			if fp == "before" {
				fp = "after"
			}
		}
		evs := watch(t, f, time.Second, 100*time.Millisecond, 5*time.Second)
		snaps := f.snaps()
		if len(snaps) != 2 {
			t.Fatalf("snapshots at %v, want a discarded one and a retry", snaps)
		}
		var kept []event
		for _, ev := range evs {
			if ev.kind == evSnapshot {
				kept = append(kept, ev)
			}
		}
		if len(kept) != 1 || kept[0].snapshot != "snap2" {
			t.Fatalf("kept snapshots %+v, want only the retry", kept)
		}
		// The retry waits a full quiet period after the change it raced.
		if gap := snaps[1] - snaps[0]; gap < time.Second {
			t.Fatalf("retry %v after the discarded snapshot, want at least the debounce", gap)
		}
	})
}

func TestWatcherReportsQuietWhenChangesRevert(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeGit{start: time.Now(), at: func(d time.Duration) string {
			if d >= 3*time.Second && d < 4*time.Second {
				return "edited"
			}
			return "clean"
		}}
		evs := watch(t, f, time.Second, 100*time.Millisecond, 8*time.Second)
		if len(f.snaps()) != 1 {
			t.Fatalf("snapshots at %v, want only the first", f.snaps())
		}
		if want := []eventKind{evSnapshot, evEditing, evQuiet}; fmt.Sprint(kinds(evs)) != fmt.Sprint(want) {
			t.Fatalf("events %v, want %v", kinds(evs), want)
		}
	})
}

func TestWatcherBacksOffAfterSnapshotErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeGit{start: time.Now(), at: func(time.Duration) string { return "x" }, failSnap: errors.New("disk full")}
		evs := watch(t, f, time.Second, 100*time.Millisecond, 5*time.Second)
		// Each failure waits another quiet period, so about one try per second.
		if n := len(f.snaps()); n < 3 || n > 5 {
			t.Fatalf("%d snapshot attempts in 5 s, want about 4", n)
		}
		if len(evs) != 1 || evs[0].kind != evError {
			t.Fatalf("events %v, want one error for the failure streak", kinds(evs))
		}
	})
}
