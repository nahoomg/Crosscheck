package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/nahoomg/crosscheck/internal/demo"
)

func runDemo(ctx context.Context, e *env, args []string) int {
	if len(args) > 0 && args[0] == "step" {
		return runDemoStep(ctx, e, args[1:])
	}
	fprintf(e.io.Err, "crosscheck: only demo step is available in this build\n")
	return exitUsage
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
