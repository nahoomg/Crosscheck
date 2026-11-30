package cli

import (
	"context"

	"github.com/nahoomg/crosscheck/internal/hook"
)

// runHook runs a Claude Code hook. Hooks always exit 0 and never write to
// stderr (SPEC §4.3), even for unknown hook names or bad flags.
func runHook(ctx context.Context, e *env, args []string) int {
	if len(args) > 0 && args[0] == "post-tool-use" {
		hook.PostToolUse(ctx, e.io.In, e.io.Out)
	}
	return exitOK
}
