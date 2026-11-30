# 0002. Use the standard library's flag package for the CLI

- **Status:** accepted
- **Date:** 2026-11-30

## Context
Crosscheck has about a dozen subcommands (SPEC §4.1), each with a few boolean or string flags. Two of them, `hook` and `mcp`, are called by other programs, so their behaviour and exit codes must be exact and easy to test. The binary should stay small, and its dependency list short enough to review.

## Decision
Parse arguments with the standard library's `flag` package, with one `FlagSet` per subcommand created with `flag.ContinueOnError`. `internal/cli` dispatches on the first argument and maps errors to the exit codes in SPEC §4.1: 0 ok, 1 failure, 2 usage error, 3 environment problem.

Details that matter:
- Every command writes to the `cli.IO` it's given, never to `os.Stdout` directly, so tests call `cli.Run` with buffers.
- A small helper lets flags follow positional arguments (`crosscheck land feat-a --dry-run`), which `flag` alone doesn't allow.
- Usage text is written by hand. Hidden commands such as `demo step` are left out of it.

## Alternatives considered
- **cobra:** generated help, shell completion and nested commands, but it pulls in several dependencies and an init-time registration style that makes command wiring harder to follow and to test with injected streams.
- **urfave/cli:** similar trade-off to cobra, with a large API for a small command set.
- **kong:** concise struct tags, but reflection-driven parsing hides how arguments map to behaviour.

## Consequences
- No third-party dependency for argument parsing, and `cli.Run` is a plain function that tests drive directly.
- Shell completion and generated man pages aren't available. They can be added later without changing the command set.
- Usage text must be kept in sync with the flags by hand. Tests cover the usage of unknown commands and exit codes.
