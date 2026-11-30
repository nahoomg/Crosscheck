package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/nahoomg/crosscheck/internal/config"
	"github.com/nahoomg/crosscheck/internal/engine"
	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/lane"
	"github.com/nahoomg/crosscheck/internal/state"
)

func runWatch(ctx context.Context, e *env, args []string) int {
	flags := newFlagSet(e, "watch", "watch [--headless] [--once]")
	headless := flags.Bool("headless", false, "print status lines instead of the dashboard")
	once := flags.Bool("once", false, "snapshot every agent, run every needed check, write the state file and exit")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return flagExit(err)
	}
	if len(pos) > 0 {
		return usageError(e, flags, "watch takes no arguments")
	}
	repo, err := e.openRepo(ctx)
	if err != nil {
		return e.fail(err)
	}
	cfg, code := e.loadConfig(repo)
	if code != exitOK {
		return code
	}
	release, err := engine.LockWatch(repo.StateDir())
	if err != nil {
		if errors.Is(err, engine.ErrWatchRunning) {
			fprintf(e.io.Err, "%v\n", err)
			return exitEnv
		}
		return e.fail(err)
	}
	defer release()

	logger, closeLog, err := openLog(repo.StateDir())
	if err != nil {
		return e.fail(err)
	}
	defer closeLog()
	lanes := lane.New(repo, laneOptions(cfg))
	if err := lanes.Ensure(ctx, cfg.Lanes); err != nil {
		return e.fail(err)
	}
	eng := engine.New(cfg, repo, state.NewStore(repo.StateDir()), lanes, logger)
	switch {
	case *once:
		if err := eng.Tick(ctx); err != nil {
			return e.fail(err)
		}
		return exitOK
	case *headless:
		return watchHeadless(ctx, e, eng)
	default:
		fprintf(e.io.Err, "crosscheck: the dashboard isn't available in this build; use watch --headless\n")
		return exitUsage
	}
}

// watchHeadless runs the engine and prints a line whenever the summary
// changes, until ctx ends.
func watchHeadless(ctx context.Context, e *env, eng *engine.Engine) int {
	updates := eng.Subscribe()
	done := make(chan error, 1)
	go func() { done <- eng.Run(ctx) }()
	last := ""
	for {
		select {
		case st := <-updates:
			if line := headlessLine(st); line != last {
				fprintf(e.io.Out, "%s %s\n", st.UpdatedAt.Local().Format("15:04:05"), line)
				last = line
			}
		case err := <-done:
			if err != nil {
				return e.fail(err)
			}
			return exitOK
		}
	}
}

// headlessLine summarises a state in one line: base, agents, the all-in
// result and every failing cell.
func headlessLine(st state.State) string {
	line := fmt.Sprintf("base %s@%s · %d %s · all-in %s",
		st.Base.Name, short(st.Base.SHA), len(st.Worktrees), plural(len(st.Worktrees), "agent"), resultGlyph(st.AllIn.Result))
	var failing []string
	for _, c := range st.Cells {
		if c.Failing() {
			kind := "check"
			if c.Kind == state.KindTextConflict {
				kind = "text"
			}
			failing = append(failing, fmt.Sprintf("%s × %s (%s)", st.Label(c.A), st.Label(c.B), kind))
		}
	}
	if len(failing) > 0 {
		line += " · failing: " + strings.Join(failing, ", ")
	}
	return line
}

// loadConfig reads .crosscheck.toml from the worktree's top level. On a
// problem it reports it and returns exit code 2.
func (e *env) loadConfig(repo *gitx.Repo) (config.Config, int) {
	path := filepath.Join(repo.TopLevel(), config.FileName)
	cfg, err := config.Load(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		fprintf(e.io.Err, "crosscheck: no %s in %s; create one with: crosscheck init\n", config.FileName, repo.TopLevel())
		return config.Config{}, exitUsage
	case err != nil:
		return config.Config{}, e.fail(err)
	}
	return cfg, exitOK
}

func laneOptions(cfg config.Config) lane.Options {
	return lane.Options{Check: cfg.Check, Install: cfg.Install, Lockfiles: cfg.Lockfiles, Keep: cfg.Keep, Timeout: cfg.CheckTimeout}
}

// openLog opens <git-common-dir>/crosscheck/crosscheck.log for the engine's
// log, so nothing but output goes to stdout.
func openLog(stateDir string) (*slog.Logger, func(), error) {
	if err := state.EnsureDir(stateDir); err != nil {
		return nil, nil, err
	}
	f, err := os.OpenFile(filepath.Join(stateDir, "crosscheck.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("opening the log file: %w", err)
	}
	return slog.New(slog.NewTextHandler(f, nil)), func() { _ = f.Close() }, nil
}
