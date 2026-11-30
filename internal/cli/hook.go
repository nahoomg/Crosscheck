package cli

import (
	"context"
	"flag"
	"io"

	"github.com/nahoomg/crosscheck/internal/hook"
)

// runHook runs a Claude Code hook. Hooks always exit 0 and never write to
// stderr (SPEC §4.3), even for unknown hook names or bad flags.
func runHook(ctx context.Context, e *env, args []string) int {
	if len(args) == 0 {
		return exitOK
	}
	switch args[0] {
	case "post-tool-use":
		hook.PostToolUse(ctx, e.io.In, e.io.Out)
	case "stop":
		flags := flag.NewFlagSet("hook stop", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		block := flags.Bool("block", false, "block the end of a turn while the agent has a failing cell")
		if flags.Parse(args[1:]) == nil {
			hook.Stop(ctx, e.io.In, e.io.Out, *block)
		}
	}
	return exitOK
}
