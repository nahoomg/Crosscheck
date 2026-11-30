package cli

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/nahoomg/crosscheck/internal/config"
	"github.com/nahoomg/crosscheck/internal/engine"
	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/state"
)

// fail prints err and returns the exit code it maps to.
func (e *env) fail(err error) int {
	msg := err.Error()
	if !strings.HasPrefix(msg, "crosscheck") {
		msg = "crosscheck: " + msg
	}
	fprintf(e.io.Err, "%s\n", msg)
	return exitCodeFor(err)
}

// exitCodeFor maps an error to an exit code (SPEC §4.1 and §7): 3 for
// environment problems, 2 for bad configuration, 1 for everything else.
func exitCodeFor(err error) int {
	switch {
	case errors.Is(err, gitx.ErrGitTooOld), errors.Is(err, gitx.ErrNotARepo),
		errors.Is(err, state.ErrUnknownVersion), errors.Is(err, engine.ErrWatchRunning):
		return exitEnv
	case errors.Is(err, config.ErrInvalid):
		return exitUsage
	}
	return exitFailure
}

// openRepo locates the repository containing the working directory.
func (e *env) openRepo(ctx context.Context) (*gitx.Repo, error) {
	dir := e.dir
	if dir == "" {
		dir = "."
	}
	return gitx.Open(ctx, dir)
}

// abs resolves p against the command's working directory.
func (e *env) abs(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	if e.dir != "" {
		return filepath.Join(e.dir, p)
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// readState opens the repository and reads its state file. missing is true
// when no watch has written one yet.
func (e *env) readState(ctx context.Context) (st state.State, repo *gitx.Repo, missing bool, err error) {
	repo, err = e.openRepo(ctx)
	if err != nil {
		return state.State{}, nil, false, err
	}
	st, err = state.NewStore(repo.StateDir()).Read()
	if errors.Is(err, fs.ErrNotExist) {
		return state.State{}, repo, true, nil
	}
	return st, repo, false, err
}
