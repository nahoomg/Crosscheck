package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/nahoomg/crosscheck/internal/state"
)

// ErrWatchRunning means another crosscheck watch holds the repository's
// watch lock.
var ErrWatchRunning = errors.New("crosscheck watch is already running for this repository")

// errLocked means a lock file is held by another process.
var errLocked = errors.New("locked")

// LockWatch takes the repository's watch lock, so only one watch runs per
// repository (SPEC §5.3). The kernel releases it if the process dies.
func LockWatch(stateDir string) (release func(), err error) {
	release, err = tryLock(filepath.Join(stateDir, "watch.lock"))
	if errors.Is(err, errLocked) {
		return nil, ErrWatchRunning
	}
	return release, err
}

// WatchRunning reports whether a watch holds the repository's watch lock.
func WatchRunning(stateDir string) bool {
	release, err := tryLock(filepath.Join(stateDir, "watch.lock"))
	if err != nil {
		return errors.Is(err, errLocked)
	}
	release()
	return false
}

// tryLock takes an exclusive flock on path, or returns errLocked at once.
func tryLock(path string) (release func(), err error) {
	if err := state.EnsureDir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errLocked
		}
		return nil, fmt.Errorf("locking %s: %w", path, err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
