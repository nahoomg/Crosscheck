package cli

import (
	"context"

	"github.com/nahoomg/crosscheck/internal/mcpserver"
)

// runMCP serves the MCP tools over stdio (SPEC §4.4). It starts outside a
// repository too; its tools then report the problem.
func runMCP(ctx context.Context, e *env, args []string) int {
	flags := newFlagSet(e, "mcp", "mcp")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return flagExit(err)
	}
	if len(pos) > 0 {
		return usageError(e, flags, "mcp takes no arguments")
	}
	if err := mcpserver.Run(ctx, e.abs("."), e.build.Version); err != nil && ctx.Err() == nil {
		return e.fail(err)
	}
	return exitOK
}
