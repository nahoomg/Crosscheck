package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/nahoomg/crosscheck/internal/config"
	"github.com/nahoomg/crosscheck/internal/demo"
	"github.com/nahoomg/crosscheck/internal/engine"
	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/lane"
	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/tui"
)

func runDemo(ctx context.Context, e *env, args []string) int {
	if len(args) > 0 && args[0] == "step" {
		return runDemoStep(ctx, e, args[1:])
	}
	flags := newFlagSet(e, "demo", "demo [--keep] [--headless]")
	keep := flags.Bool("keep", false, "keep the demo repository instead of deleting it")
	headless := flags.Bool("headless", false, "print the narration as plain lines instead of showing the dashboard")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return flagExit(err)
	}
	if len(pos) > 0 {
		return usageError(e, flags, "demo takes no arguments")
	}
	dir, err := os.MkdirTemp("", "crosscheck-demo-")
	if err != nil {
		return e.fail(err)
	}
	if *keep {
		defer fprintf(e.io.Out, "kept the demo repository: %s\n", dir)
	} else {
		defer func() { _ = os.RemoveAll(dir) }()
	}
	fprintf(e.io.Out, "demo repository: %s\n", dir)
	if err := demo.Setup(ctx, dir); err != nil {
		return e.fail(err)
	}
	return playDemo(ctx, e, dir, *headless)
}

// playDemo runs the engine on dir/main and plays the tour (SPEC §4.7).
func playDemo(ctx context.Context, e *env, dir string, headless bool) int {
	main := filepath.Join(dir, "main")
	repo, err := gitx.Open(ctx, main)
	if err != nil {
		return e.fail(err)
	}
	cfg, err := config.Load(filepath.Join(main, config.FileName))
	if err != nil {
		return e.fail(err)
	}
	logger, closeLog, err := openLog(repo.StateDir())
	if err != nil {
		return e.fail(err)
	}
	defer closeLog()
	lanes := lane.New(repo, laneOptions(cfg))
	if err := lanes.Ensure(ctx, cfg.Lanes); err != nil {
		return e.fail(err)
	}
	eng := tuiEngine{engine.New(cfg, repo, state.NewStore(repo.StateDir()), lanes, logger)}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	engDone := make(chan error, 1)
	go func() { engDone <- eng.Run(ctx) }()

	var playErr error
	if headless {
		playErr = demo.Play(ctx, dir, eng, demo.Lines{W: e.io.Out})
	} else {
		dash := tui.NewDashboard(ctx, eng, tui.Options{NoColor: os.Getenv("NO_COLOR") != ""})
		played := make(chan error, 1)
		go func() {
			err := demo.Play(ctx, dir, eng, dash)
			if err != nil {
				dash.Quit() // a stuck step ends the demo (SPEC §4.7)
			}
			played <- err
		}()
		runErr := dash.Run()
		cancel()
		playErr = <-played
		if errors.Is(playErr, context.Canceled) {
			playErr = nil // the viewer quit early
		}
		if runErr != nil && playErr == nil {
			playErr = runErr
		}
	}
	cancel()
	if err := <-engDone; err != nil && playErr == nil {
		playErr = err
	}
	if playErr != nil {
		fprintf(e.io.Err, "crosscheck: demo: %v\n", playErr)
		return exitFailure
	}
	return exitOK
}

// runDemoStep plays one scripted step (SPEC §12.2). It's hidden from usage.
func runDemoStep(ctx context.Context, e *env, args []string) int {
	flags := newFlagSet(e, "demo step", "demo step NAME DIR")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return flagExit(err)
	}
	if len(pos) != 2 {
		return usageError(e, flags, fmt.Sprintf("demo step needs a step name (%s) and a directory", demo.StepList()))
	}
	if err := demo.Step(ctx, pos[0], e.abs(pos[1])); err != nil {
		if errors.Is(err, demo.ErrUnknownStep) {
			return usageError(e, flags, err.Error())
		}
		return e.fail(err)
	}
	return exitOK
}
