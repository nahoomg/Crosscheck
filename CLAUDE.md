# Crosscheck

Crosscheck is a Go CLI for developers who run several coding agents in git worktrees. It snapshots each agent's uncommitted work without touching the worktree, merges the snapshots in memory, and runs the project's own check command on the merged code in scratch worktrees called lanes. When a merge fails the check, it finds the responsible pair of branches and tells those agents through a Claude Code hook, an MCP server or JSON. `crosscheck land` merges a finished branch only after the merge passes the check, then moves the base branch with a compare-and-swap.

Docs, read by path (don't @-import them): spec `docs/SPEC.md`, phases `docs/PLAN.md`, session log `docs/PROGRESS.md`, decisions `docs/adr/`.

## Session protocol (every session)
1. Read `docs/PLAN.md` and `docs/PROGRESS.md` first, then the `docs/SPEC.md` sections the current phase cites.
2. Work only on the next unchecked phase. Never start the phase after it.
3. Before ending: tick finished tasks in `docs/PLAN.md`, append a `docs/PROGRESS.md` entry from its template, and commit both.
4. The `ship-phase` skill (`/ship-phase`) runs the whole loop for one phase.

## Commands
- Install tools: `make tools` (golangci-lint into `bin/tools/`; `make lint` installs it on first use)
- Build: `make build` (writes `bin/crosscheck`)
- Run: `go run ./cmd/crosscheck <subcommand>`
- Before every commit: `make check` (vet, lint, then `go test -race ./...`)
- All tests: `go test ./...`
- One test: `go test ./internal/engine -run TestName -count=1 -v`
- Typecheck only: `go vet ./...`
- Lint: `make lint`
- Format: `make fmt`
- End-to-end test: `make e2e`
- Throwaway demo repo: `go run ./cmd/crosscheck demo step setup "$(mktemp -d)"`
- Exit codes: check them on the built binary (`./bin/crosscheck`), because `go run` replaces them with 1.

## Architecture boundaries (what may import what)
- `cmd/crosscheck` imports only `internal/cli`. `internal/cli` wires everything.
- `internal/engine` imports `gitx`, `lane`, `state` and `config`. Never `tui`, `hook`, `mcpserver` or `demo`.
- `internal/lane` imports `gitx`. It takes plain options, not `config`.
- `internal/hook` and `internal/mcpserver` import `state`, plus `gitx` only to locate the repository (`gitx.Open`).
- `internal/tui` imports `state` only. It declares the small interface it needs from the engine, and `cli` passes the engine in.
- `internal/demo` imports `gitx` and `state`, and declares its own engine interface the same way. It plays the agents in a throwaway repo, and it's the only code allowed to write to worktrees.
- `gitx`, `state` and `config` import only the standard library, plus the TOML library in `config`.
- Every git process starts in `internal/gitx`. No other package runs git.

## Rules that differ from defaults
- The engine never writes to an agent's worktree, index or branch. `gitx` sets `GIT_OPTIONAL_LOCKS=0` on every call, and snapshots use a temporary `GIT_INDEX_FILE`.
- `go.mod` targets Go 1.26. Don't use APIs added in Go 1.27 (generic methods, `encoding/json/v2`, `uuid`). If a dependency forces the `go` line above 1.26, stop and ask the human.
- Wrap errors with `fmt.Errorf("doing x: %w", err)`. Sentinel errors live in the package that returns them. Never panic on user input or git output.
- Every function that starts a process takes `ctx context.Context` as its first argument.
- No global mutable state. The engine's scheduler goroutine is the only writer of engine state; other goroutines send it messages.
- Briefs (text shown to agents) state facts in at most 2,000 characters, with ANSI and control characters stripped. Never phrase a brief as an instruction to the model.
- Logging uses `log/slog`. In TUI mode, log to `<git-common-dir>/crosscheck/crosscheck.log`, never to stdout.
- CLI parsing uses stdlib `flag`, one `FlagSet` per subcommand. Exit codes: 0 ok, 1 failure, 2 usage error, 3 environment problem.
- Bubble Tea v2 lives at `charm.land/bubbletea/v2` (with `charm.land/lipgloss/v2` and `charm.land/bubbles/v2`). Its API differs from v1: key events are `tea.KeyPressMsg`, and screen options are fields on the `tea.View` that `View()` returns. Read upstream `UPGRADE_GUIDE_V2.md` before writing TUI code.
- MCP uses the official SDK, `github.com/modelcontextprotocol/go-sdk/mcp`.

## Testing rules
- Every acceptance criterion in `docs/SPEC.md` has at least one test, named after it where practical (`TestAC3_1_SemanticConflictDetected`).
- Git behaviour is tested against real git in `t.TempDir()` repos built with `internal/testutil`. Never touch the developer's own repos.
- Pure-Go timing (debounce, scheduling, cancellation with fake runners) runs inside `testing/synctest` bubbles. Tests with real processes use real time and poll with a deadline. No fixed `time.Sleep` waits.
- Tests pass with `-race` and need no network.
- `internal/e2e` runs the main flow (SPEC §12) against the built binary.

## Git rules
- One branch per phase, `phase-<N>-<slug>`, cut from an up-to-date main: `git switch main && git pull --ff-only`.
- Conventional Commits (`feat:`, `fix:`, `test:`, `refactor:`, `docs:`, `build:`, `ci:`, `chore:`): one logical change per commit, imperative mood, subject of at most 72 characters.
- From the first code commit on, every commit builds and passes `make check`. Each `feat` commit includes the tests for what it adds.
- Use the planned commit messages in `docs/PLAN.md`. Record any deviation, and why, in PROGRESS.
- Never commit secrets, `.env` files, `bin/`, `dist/` or `.claude/state/`.
- Never force-push and never push to main. The only push to main is Phase 0's initial `gh repo create --push`.
- One PR per phase, opened with `gh pr create`. The human merges it with a merge commit (no squash, no rebase).

## Known gotchas
- `git merge-tree --write-tree` needs git 2.38 or later; `gitx.Open` enforces it.
- Plain `git status` can take the index lock and break an agent's concurrent `git add`. That's why `GIT_OPTIONAL_LOCKS=0` is always set.
- Lanes are git worktrees under `<git-common-dir>/crosscheck/lanes/`, so discovery must skip them.
- If base is checked out in a worktree, never move its ref with `update-ref`. Use `merge --ff-only` inside that worktree (SPEC §6.8).
- Kill checks by process group (`Setpgid: true`, then signal `-pgid`), and set `cmd.WaitDelay`. Otherwise a child that holds the output pipe hangs `Wait`.
- The Stop hook blocks the end of a turn while `go vet` or `go test` fails, and gives up after 3 tries. Fix the failure; never work around the hook. Only the human may create `.claude/state/allow-red` to pause it.
- Pro plan limits: one phase per session. If usage runs low, stop at a green commit, write PROGRESS with the exact next step, and end the session.
