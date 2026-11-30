# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.0.0] - 2026-11-30

### Added

- `crosscheck version` prints the version, commit and build date.
- `crosscheck init [--force]` writes `.crosscheck.toml` with a check detected from the project (Go, pnpm, npm, Cargo, Python, or `make test`) and the base branch detected from git.
- Snapshots of every agent worktree's uncommitted work, taken without touching the worktree, its index or its branch, once its files have been quiet for the debounce time.
- In-memory merges of every pair of agents and of each agent with base, with text conflicts listed per file, and the all-in merge of everyone.
- The project's own check run on the merged code in reusable lanes: process groups that stop within 3 s when work goes stale, a timeout, lockfile-gated installs and kept dependency directories.
- Attribution of an all-in failure to the pairs of branches that cause it, within `max_attribution_checks`, and a retry that marks checks that pass on a second run as flaky.
- `crosscheck watch` with a keyboard-driven dashboard: the matrix of cells, a detail panel, rechecks with `r` and landing with `L`. `--headless` prints one line per change, and `--once` runs a single cycle for scripts and CI.
- `crosscheck status [--json] [--worktree PATH]` and `crosscheck brief --worktree PATH [--json]`, which read the state file and warn when no watch is running.
- Briefs: short, factual, sanitized notes for the agents whose branches break each other, or whose branch breaks after base moves.
- Claude Code hooks: `crosscheck hook post-tool-use` delivers briefs on the agent's next tool call, and `crosscheck hook stop --block` optionally holds the end of a turn while its branch fails. `crosscheck hooks print [--block]` prints the settings, the MCP registration and an AGENTS.md paragraph.
- `crosscheck mcp`, an MCP server over stdio with the `crosscheck_status` and `crosscheck_brief` tools.
- `crosscheck land WORKTREE-PATH|BRANCH [--dry-run]`, which merges a finished branch only after the merge passes the check, moves base with a compare-and-swap (or a fast-forward of a checked-out base) and retries once when base moves.

[Unreleased]: https://github.com/nahoomg/crosscheck/compare/v1.0.0...HEAD
[1.0.0]: https://github.com/nahoomg/crosscheck/releases/tag/v1.0.0
