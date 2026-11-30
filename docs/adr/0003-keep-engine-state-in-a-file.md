# 0003. Keep engine state in a file

- **Status:** accepted
- **Date:** 2026-11-30

## Context
One `crosscheck watch` process computes the merge matrix, but many short-lived processes need to read it:
- the Claude Code hooks, which run once per tool call and must answer within their timeout;
- the MCP server, started by each agent;
- `crosscheck status` and `crosscheck brief`, run by people and by agents that have neither hooks nor MCP;
- separate `watch --once` runs, which continue brief numbering from the last run (SPEC §5.4).

Readers must never see a half-written result, and a reader that crashes must not affect the engine. Hooks also record which briefs they've delivered, and that write mustn't contend with the engine's writes.

## Decision
The engine writes its whole state to `<git-common-dir>/crosscheck/state.json` after each change. It writes a temporary file in the same directory, syncs it, then renames it over the old file. Readers load the file whenever they need it. Hooks keep their own small files under `delivered/`, which the engine never writes.

Details that matter:
- The file has a `version` field. Readers reject any other version with exit 3, so a newer engine can't be misread by an older reader.
- The directory is mode 0700 and its files 0600, because check output can contain secrets.
- Only the newest 50 briefs and 20 errors are kept, so the file stays small enough to read on every hook call.
- The location is inside the git common directory, so every worktree of a repository finds the same state, and `git status` never shows it.

## Alternatives considered
- **A local socket or HTTP server in the watch process:** fresher data, but every reader would fail or hang when no watch is running, which would break hooks, and the server adds a protocol to version and secure.
- **SQLite:** transactional and queryable, but it needs cgo or a large pure-Go driver, and concurrent access from short-lived processes brings locking problems that one atomic file doesn't have.
- **One file per cell or per worktree:** smaller writes, but a reader could combine files from different cycles and see an inconsistent matrix.

## Consequences
- Readers are simple, fast and independent of the engine: with no watch running, they show the last results and say how old they are.
- A rename is atomic on the same filesystem, so a reader sees the old state or the new one, never a mix.
- Every change rewrites the whole file. That's fine at the expected size (2–8 agents), and the TUI limits redraws separately.
- Freshness depends on the engine writing promptly; the TUI gets updates through an in-process subscription instead of polling the file.
