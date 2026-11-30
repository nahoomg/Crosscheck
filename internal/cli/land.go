package cli

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/nahoomg/crosscheck/internal/engine"
	"github.com/nahoomg/crosscheck/internal/lane"
	"github.com/nahoomg/crosscheck/internal/state"
)

func runLand(ctx context.Context, e *env, args []string) int {
	flags := newFlagSet(e, "land", "land WORKTREE-PATH|BRANCH [--dry-run]")
	dryRun := flags.Bool("dry-run", false, "merge and check, but don't move the base branch")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return flagExit(err)
	}
	if len(pos) != 1 {
		return usageError(e, flags, "land needs one worktree path or branch name")
	}
	repo, err := e.openRepo(ctx)
	if err != nil {
		return e.fail(err)
	}
	cfg, code := e.loadConfig(repo)
	if code != exitOK {
		return code
	}
	logger, closeLog, err := openLog(repo.StateDir())
	if err != nil {
		return e.fail(err)
	}
	defer closeLog()
	eng := engine.New(cfg, repo, state.NewStore(repo.StateDir()), lane.New(repo, laneOptions(cfg)), logger)

	// A path is resolved against the working directory; anything else is a
	// branch name.
	target := pos[0]
	if fi, err := os.Stat(e.abs(target)); err == nil && fi.IsDir() {
		target = e.abs(target)
	}
	res, err := eng.Land(ctx, target, *dryRun)
	for _, n := range res.Notes {
		fprintf(e.io.Out, "%s\n", n)
	}
	if err != nil {
		fprintf(e.io.Err, "crosscheck: %s\n", landFailure(err, res))
		return exitCodeFor(err)
	}
	fprintf(e.io.Out, "%s\n", landSuccess(res))
	return exitOK
}

// landSuccess is the line land prints when it's done (SPEC §6.8 step 7).
func landSuccess(res engine.LandResult) string {
	switch {
	case res.Already:
		return res.Branch + " is already in " + res.Base + "; nothing to land"
	case res.DryRun:
		return "would land " + res.Branch + " into " + res.Base + " at " + short(res.Commit) + "; the check passed on the merge"
	default:
		return "landed " + res.Branch + " into " + res.Base + " at " + short(res.Commit)
	}
}

// landFailure describes why land stopped, with the changed files or the
// check's output when that's the reason.
func landFailure(err error, res engine.LandResult) string {
	msg := err.Error()
	switch {
	case errors.Is(err, engine.ErrDirtyWorktree):
		msg += "; changed files:\n  " + strings.Join(res.Dirty, "\n  ")
	case errors.Is(err, engine.ErrCheckFailed):
		msg += ": " + res.Check
	}
	return msg
}
