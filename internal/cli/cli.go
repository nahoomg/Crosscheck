// Package cli parses subcommands and flags and wires the other packages
// together. It is the only package cmd/crosscheck imports.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

// IO holds the standard streams a command reads and writes.
type IO struct {
	In       io.Reader
	Out, Err io.Writer
}

// BuildInfo describes the binary, as set by the release build.
type BuildInfo struct{ Version, Commit, Date string }

// Exit codes (SPEC §4.1).
const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
	exitEnv     = 3
)

// env is what every command receives.
type env struct {
	io    IO
	build BuildInfo
	dir   string // working directory; "" means the process's own
}

type command struct {
	name   string
	usage  string // flags and arguments after the name
	short  string
	hidden bool
	run    func(ctx context.Context, e *env, args []string) int
}

// commands lists the subcommands in the order usage prints them.
func commands() []command {
	return []command{
		{name: "init", usage: "[--force]", short: "write .crosscheck.toml with detected defaults", run: runInit},
		{name: "watch", usage: "[--headless] [--once]", short: "run the engine (TUI unless --headless)", run: runWatch},
		{name: "status", usage: "[--json] [--worktree PATH]", short: "print the current matrix from the state file", run: runStatus},
		{name: "brief", usage: "--worktree PATH [--json]", short: "print the latest brief for a worktree", run: runBrief},
		{name: "land", usage: "WORKTREE-PATH|BRANCH [--dry-run]", short: "land a finished branch onto base", run: runLand},
		{name: "hook", usage: "post-tool-use", short: "Claude Code PostToolUse hook (JSON on stdin and stdout)", run: runHook},
		{name: "hook", usage: "stop [--block]", short: "Claude Code Stop hook", run: runHook},
		{name: "hooks", usage: "print [--block]", short: "print settings.json, MCP and AGENTS.md snippets", run: runHooks},
		{name: "mcp", short: "MCP server over stdio", run: runMCP},
		{name: "demo", usage: "[--keep] [--headless]", short: "scripted 30-second tour in a throwaway repo", run: runDemo},
		{name: "version", short: "print the version", run: runVersion},
	}
}

// Run executes one crosscheck invocation and returns its exit code.
func Run(ctx context.Context, args []string, stdio IO, build BuildInfo) int {
	return runAt(ctx, "", args, stdio, build)
}

// runAt is Run with an explicit working directory, so tests needn't chdir.
func runAt(ctx context.Context, dir string, args []string, stdio IO, build BuildInfo) int {
	e := &env{io: stdio, build: build, dir: dir}
	if len(args) == 0 {
		usage(stdio.Err)
		return exitUsage
	}
	switch args[0] {
	case "help", "-h", "-help", "--help":
		usage(stdio.Out)
		return exitOK
	}
	for _, c := range commands() {
		if c.name == args[0] {
			return c.run(ctx, e, args[1:])
		}
	}
	fprintf(stdio.Err, "crosscheck: unknown command %q\n\n", args[0])
	usage(stdio.Err)
	return exitUsage
}

func usage(w io.Writer) {
	var b strings.Builder
	b.WriteString("Crosscheck checks that agents' branches still merge and pass the project's check.\n\n")
	b.WriteString("Usage:\n  crosscheck <command> [flags]\n\nCommands:\n")
	width := 0
	for _, c := range commands() {
		if !c.hidden {
			width = max(width, len(c.name+" "+c.usage))
		}
	}
	for _, c := range commands() {
		if c.hidden {
			continue
		}
		fmt.Fprintf(&b, "  %-*s  %s\n", width, strings.TrimSpace(c.name+" "+c.usage), c.short)
	}
	fprintf(w, "%s", b.String())
}

// fprintf writes formatted text and ignores write errors. The writers are the
// process's own stdout and stderr, and nothing useful can be done when they
// fail.
func fprintf(w io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(w, format, a...)
}

// newFlagSet returns a FlagSet that reports errors instead of exiting, and
// prints its usage to stderr.
func newFlagSet(e *env, name, usageLine string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(e.io.Err)
	fs.Usage = func() {
		fprintf(e.io.Err, "Usage: crosscheck %s\n", usageLine)
		fs.PrintDefaults()
	}
	return fs
}

// parseArgs parses flags that may appear before or after positional
// arguments, and returns the positional ones. A bare "--" ends flag parsing.
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return pos, nil
		}
		// flag stops at "--" and drops it, so rest[0] after a "--" is positional
		// too; treat everything after it as positional.
		if consumedDoubleDash(args, rest) {
			return append(pos, rest...), nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}

// consumedDoubleDash reports whether flag parsing of args stopped at "--".
func consumedDoubleDash(args, rest []string) bool {
	i := len(args) - len(rest) - 1
	return i >= 0 && args[i] == "--"
}

// usageError reports a usage problem and returns exitUsage.
func usageError(e *env, fs *flag.FlagSet, msg string) int {
	fprintf(e.io.Err, "crosscheck: %s\n", msg)
	if fs != nil {
		fs.Usage()
	}
	return exitUsage
}

// flagExit maps a flag parsing error to an exit code.
func flagExit(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	return exitUsage
}

func runVersion(_ context.Context, e *env, args []string) int {
	fs := newFlagSet(e, "version", "version")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return flagExit(err)
	}
	if len(pos) > 0 {
		return usageError(e, fs, "version takes no arguments")
	}
	fprintf(e.io.Out, "crosscheck %s (commit %s, built %s)\n", e.build.Version, e.build.Commit, e.build.Date)
	return exitOK
}
