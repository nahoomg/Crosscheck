// Package lane runs the project's check in lanes: scratch worktrees under
// <git-common-dir>/crosscheck/lanes, reused between checks and guarded by
// per-lane file locks. It never touches an agent's worktree.
package lane

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"github.com/nahoomg/crosscheck/internal/gitx"
)

// MaxLanes is the most pool lanes a repository can have.
const MaxLanes = 8

// LandLane is the lane `crosscheck land` uses, outside the pool.
const LandLane = "land"

// lockReason marks lane worktrees in `git worktree list`.
const lockReason = "crosscheck lane"

// ErrBusy means another process holds the lane.
var ErrBusy = errors.New("lane is in use")

// Options configure the check. The engine fills them from .crosscheck.toml,
// so this package never imports config.
type Options struct {
	Check     string        // run as sh -c "<check>"
	Install   string        // run before the check when the lockfiles change
	Lockfiles []string      // paths whose content triggers Install
	Keep      []string      // ignored paths that survive cleaning
	Timeout   time.Duration // applies to Install and Check separately
}

// Manager owns one repository's lanes.
type Manager struct {
	repo *gitx.Repo
	opts Options
	dir  string
}

// New returns a manager for repo's lanes.
func New(repo *gitx.Repo, opts Options) *Manager {
	return &Manager{repo: repo, opts: opts, dir: Dir(repo)}
}

// Dir is the directory that holds repo's lanes.
func Dir(repo *gitx.Repo) string { return filepath.Join(repo.StateDir(), "lanes") }

// Dir is the directory holding every lane, so discovery can skip them.
func (m *Manager) Dir() string { return m.dir }

// Path is the worktree directory of lane name.
func (m *Manager) Path(name string) string { return filepath.Join(m.dir, name) }

var poolName = regexp.MustCompile(`^[1-8]$`)

func validName(name string) error {
	if name == LandLane || poolName.MatchString(name) {
		return nil
	}
	return fmt.Errorf("invalid lane name %q", name)
}

// Ensure creates pool lanes 1 to n that don't exist yet, and removes idle
// pool lanes above n.
func (m *Manager) Ensure(ctx context.Context, n int) error {
	if n < 1 || n > MaxLanes {
		return fmt.Errorf("lane count %d is outside 1 to %d", n, MaxLanes)
	}
	for i := 1; i <= MaxLanes; i++ {
		name := strconv.Itoa(i)
		var err error
		if i <= n {
			err = m.withLock(ctx, name, func() error { return m.ensureLane(ctx, name) })
		} else {
			err = m.removeIdle(ctx, name)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// withLock runs fn while holding lane name's lock.
func (m *Manager) withLock(ctx context.Context, name string, fn func() error) error {
	release, err := m.Acquire(ctx, name)
	if err != nil {
		return err
	}
	defer release()
	return fn()
}

// ensureLane creates lane name's worktree unless a usable one exists. The
// caller holds the lane's lock.
func (m *Manager) ensureLane(ctx context.Context, name string) error {
	path := m.Path(name)
	wts, err := m.repo.Worktrees(ctx)
	if err != nil {
		return err
	}
	var entry *gitx.Worktree
	for i := range wts {
		if wts[i].Path == path {
			entry = &wts[i]
		}
	}
	_, statErr := os.Stat(filepath.Join(path, ".git"))
	switch {
	case entry != nil && statErr == nil && !entry.Prunable:
		if !entry.Locked {
			return m.repo.LockWorktree(ctx, path, lockReason)
		}
		return nil
	case entry != nil:
		// Registered but its directory is gone or broken: forget it first.
		_ = m.repo.UnlockWorktree(ctx, path)
		_ = os.RemoveAll(path)
		if err := m.repo.PruneWorktrees(ctx); err != nil {
			return err
		}
	default:
		// A leftover directory git doesn't know about.
		if err := os.RemoveAll(path); err != nil {
			return fmt.Errorf("removing stale lane %s: %w", path, err)
		}
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return fmt.Errorf("creating %s: %w", m.dir, err)
	}
	if err := m.repo.AddDetachedWorktree(ctx, path); err != nil {
		return err
	}
	return m.repo.LockWorktree(ctx, path, lockReason)
}

// removeIdle deletes pool lane name if it exists and nobody holds it.
func (m *Manager) removeIdle(ctx context.Context, name string) error {
	path := m.Path(name)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	release, err := m.TryAcquire(name)
	if errors.Is(err, ErrBusy) {
		return nil // in use by another process; leave it
	}
	if err != nil {
		return err
	}
	defer release()
	_ = m.repo.UnlockWorktree(ctx, path)
	if err := m.repo.RemoveWorktree(ctx, path); err != nil {
		// Not a registered worktree: remove the directory and forget it.
		if rmErr := os.RemoveAll(path); rmErr != nil {
			return fmt.Errorf("removing lane %s: %w", path, rmErr)
		}
		return m.repo.PruneWorktrees(ctx)
	}
	return nil
}

// Acquire takes lane name's lock, waiting until it's free or ctx ends. The
// lock is an flock on <lanes>/<name>.lock, so the kernel releases it if the
// process dies.
func (m *Manager) Acquire(ctx context.Context, name string) (release func(), err error) {
	for {
		release, err := m.TryAcquire(name)
		if !errors.Is(err, ErrBusy) {
			return release, err
		}
		t := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, fmt.Errorf("waiting for lane %s: %w", name, ctx.Err())
		case <-t.C:
		}
	}
}

// TryAcquire takes lane name's lock, or returns ErrBusy at once.
func (m *Manager) TryAcquire(name string) (release func(), err error) {
	if err := validName(name); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating %s: %w", m.dir, err)
	}
	f, err := os.OpenFile(filepath.Join(m.dir, name+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("opening the lock of lane %s: %w", name, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("lane %s: %w", name, ErrBusy)
		}
		return nil, fmt.Errorf("locking lane %s: %w", name, err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
