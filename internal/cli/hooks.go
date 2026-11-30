package cli

import (
	"context"
	"strings"
)

// Snippets printed by hooks print (SPEC §4.3).
const (
	postToolUseHook = `      { "matcher": "*",
        "hooks": [ { "type": "command", "command": "crosscheck hook post-tool-use", "timeout": 10 } ] }`
	stopHook = `      { "hooks": [ { "type": "command", "command": "crosscheck hook stop --block", "timeout": 10 } ] }`

	mcpCommand = "claude mcp add crosscheck -- crosscheck mcp"

	agentsParagraph = "Crosscheck watches the git worktrees in this repository and checks that " +
		"their branches still pass the project's check when merged. Before you finish a task, run " +
		"`crosscheck status --json --worktree \"$PWD\"` and read the cells that involve your worktree: " +
		"`check_fail` means your branch fails the check when merged with the other side of the cell, and " +
		"`text_conflict` means git can't merge the two cleanly. `crosscheck brief --worktree \"$PWD\"` prints the details."
)

func runHooks(_ context.Context, e *env, args []string) int {
	if len(args) == 0 || args[0] != "print" {
		fprintf(e.io.Err, "Usage: crosscheck hooks print [--block]\n")
		return exitUsage
	}
	flags := newFlagSet(e, "hooks print", "hooks print [--block]")
	block := flags.Bool("block", false, "also print the Stop hook that blocks the end of a turn while a cell fails")
	pos, err := parseArgs(flags, args[1:])
	if err != nil {
		return flagExit(err)
	}
	if len(pos) > 0 {
		return usageError(e, flags, "hooks print takes no arguments")
	}
	fprintf(e.io.Out, "%s", hooksText(*block))
	return exitOK
}

// hooksText is the output of hooks print.
func hooksText(block bool) string {
	var b strings.Builder
	b.WriteString("Claude Code hooks: merge this into .claude/settings.json (or ~/.claude/settings.json):\n\n")
	b.WriteString("{\n  \"hooks\": {\n    \"PostToolUse\": [\n" + postToolUseHook + "\n    ]")
	if block {
		b.WriteString(",\n    \"Stop\": [\n" + stopHook + "\n    ]")
	}
	b.WriteString("\n  }\n}\n\n")
	b.WriteString("MCP server, so Claude Code can ask for status itself:\n\n  " + mcpCommand + "\n\n")
	b.WriteString("Other agents (Codex, Cursor, Gemini CLI and others): add this paragraph to AGENTS.md:\n\n")
	b.WriteString(agentsParagraph + "\n")
	return b.String()
}
