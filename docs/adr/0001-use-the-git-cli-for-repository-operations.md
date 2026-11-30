# 0001. Use the git CLI for all repository operations

- **Status:** accepted
- **Date:** 2026-12-01

## Context
Crosscheck needs to:
- snapshot dirty worktrees without touching them;
- merge commits in memory and list conflicted files;
- create commits from trees;
- compute merge bases;
- update refs with compare-and-swap semantics.

It must behave exactly like the git the developer already uses: the same `.gitignore` rules, filters, worktree layout and merge algorithm (`ort`). Users' git versions vary, and the tool must ship as one static binary for Linux and macOS.

## Decision
Every repository operation shells out to the user's `git` (2.38 or later) through one helper in `internal/gitx`. The helper:
- sets `GIT_OPTIONAL_LOCKS=0`, `LC_ALL=C` and `GIT_TERMINAL_PROMPT=0`;
- uses machine-readable formats (`--porcelain=v2 -z`, `merge-tree --write-tree --name-only -z`);
- wraps failures with the subcommand and stderr.

The operations map to git commands like this:

| Operation | git commands |
|---|---|
| Snapshot | a temporary `GIT_INDEX_FILE`, seeded from a copy of the worktree's index, then `add -A`, `write-tree` and `commit-tree` |
| In-memory merge | `merge-tree --write-tree` |
| Base update | `update-ref <ref> <new> <old>` |

## Alternatives considered
- **go-git:** pure Go with no subprocesses, but it has no equivalent of `merge-tree --write-tree` and its merge support is limited. Its ignore and filter behaviour can also diverge from git's, which would make results untrustworthy.
- **libgit2 via cgo:** mature, but cgo breaks simple static cross-compilation, and its merge behaviour differs from git's `ort` strategy.
- **gitoxide (Rust):** would force a second language and a foreign-function interface.

## Consequences
- Results match the developer's own git, including `ort` merges and every ignore rule.
- Each operation costs a process spawn, which takes milliseconds. The Phase 1 benchmarks measure this against the SPEC §7 targets.
- git 2.38 or later is a hard requirement, enforced at startup with a clear error.
- Parsing depends on git's documented machine-readable formats, which are stable across versions.
- Tests need real git, so integration tests build temporary repositories.
