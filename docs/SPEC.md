# Crosscheck: specification (v1.0.0)

## 1. Summary

Crosscheck is a local, open-source (MIT) Go CLI. While several coding agents work in separate git worktrees of one repository, it does four things:

1. **Watches.** It snapshots each worktree's uncommitted state into private git objects, without changing anything the agent sees.
2. **Checks.** It merges the snapshots in memory and runs the project's own check command (for example `go build ./...` or `pnpm tsc --noEmit`) on the merged code, in scratch worktrees called lanes. When a merge fails, it finds the pair of branches that causes it.
3. **Tells.** It gives each affected agent a short, factual brief, through a Claude Code hook, an MCP tool, or JSON for any other agent.
4. **Lands.** `crosscheck land` merges a finished branch into the base branch only after the merge passes the check. It then moves the base branch with a compare-and-swap, so main stays green.

**Magic moment (30 seconds, `crosscheck demo`).**
1. Agent A renames a function and updates its callers. Agent B adds a new call to the old name.
2. git sees no conflict, because the agents touched different files.
3. Within seconds the dashboard's A × B cell turns red and shows the failure, and agent B gets the brief on its next tool call.
4. `crosscheck land` lands A and tells B that main moved. Once B adapts, it lands B too. main is never red.

**What "adapt" means:** B can't use A's new name until A lands, because the rename isn't in B's tree. Crosscheck's value is that B finds out while it's still working, and that landing keeps main green while branches land one at a time.

## 2. Problem and users

Worktrees isolate agents' files, which also hides integration problems until merge time. Clean textual merges can still break the build: a rename meets a new caller, a function signature changes, or two agents pick the same migration number. Existing tools take one of three approaches:
- detect only textual conflicts (Clash);
- offer an LLM's opinion (Switchman);
- land changes one at a time after the fact (local merge queues).

**Users:** developers running 2–8 local agents (Claude Code, Codex, Cursor, Gemini CLI, Conductor, Emdash, Claude Squad) in git worktrees on Linux or macOS, in repos whose fast check runs in about a minute or less.

## 3. Scope

### 3.1 MVP features and acceptance criteria

**Terms**
- An **agent** is any worktree that isn't a lane and doesn't have base checked out.
- A **cell** is the result for a pair of agents (A, B), or for one agent merged with base. The second kind is a **base cell**, shown on the matrix diagonal.

**F1. Snapshots without touching worktrees**
- **AC1.1** Given a repo with two agents and uncommitted edits in one, When the engine snapshots it, Then:
  - a commit exists at `refs/crosscheck/snapshots/<id>` whose tree contains the edits, including untracked files that aren't ignored;
  - the worktree's index file (bytes and modification time) and its `git --no-optional-locks status --porcelain=v1` output are unchanged.
- **AC1.2** Given a worktree whose files change every 500 ms, When `debounce` is 2 s, Then no snapshot is taken until 2 s pass with no change.
- **AC1.3** Given files change while a snapshot is being taken, When the fingerprint after the snapshot differs from the one before, Then the snapshot is discarded and retried after the next quiet period.
- **AC1.4** Given lanes exist and base is checked out in the main worktree, When worktrees are discovered, Then neither the lanes nor the main worktree is an agent.
- **AC1.5** Given git older than 2.38 is first on `PATH`, When a subcommand that needs git starts, Then it exits 3 and prints the version it found, for example `crosscheck needs git 2.38 or later (found 2.30.0)`.

**F2. Merge matrix**
- **AC2.1** Given two agents that change the same line differently, When a cycle runs, Then cell (A, B) is `text_conflict` and lists the file.
- **AC2.2** Given two agents that change different files, When a cycle runs, Then cell (A, B) isn't `text_conflict`.
- **AC2.3** Given base has advanced:
  - When agent W's snapshot no longer merges cleanly with base, Then W's base cell is `text_conflict`.
  - When it merges cleanly but W's HEAD doesn't contain the base tip, Then W has `behind: true` in state, and the TUI marks W's row with `↓`.

**F3. Checks, cancellation and attribution**
- **AC3.1** Given the demo scenario after its `rename` and `use-old` steps (SPEC §12), When a cycle runs, Then:
  - cell (feat-a, feat-b) is `check_fail` and its output contains `user_email`;
  - the base cells of feat-a and feat-b are `clean`;
  - git reports no text conflict.
- **AC3.2** Given a running check that includes agent W at generation n, When W changes and reaches generation n+1, Then the check's whole process group is terminated within 3 s, and a new check is scheduled after the next quiet period.
- **AC3.3** Given a check runs past `check_timeout`, Then its process group is killed, and the result is an error naming the configured duration, for example `check timed out after 5m0s`.
- **AC3.4** Given `flaky_retry = true` and a check that fails once and then passes on an immediate re-run, Then the cell is `clean` with `flaky: true`, and the TUI shows `flaky?`.
- **AC3.5** Given a lane checks out a new commit:
  - When the lockfile hash is unchanged, Then `install` doesn't run.
  - When the lockfile changed, Then `install` runs once, before the check.
- **AC3.6** Given three agents where only A × B fails, Then:
  - cell (A, B) is `check_fail`, and cells (A, C) and (B, C) are `clean`;
  - at most `max_attribution_checks` new check runs happen after the all-in failure.

**F4. Feedback to agents**
- **AC4.1** Given an undelivered brief for agent W, When `crosscheck hook post-tool-use` receives a PostToolUse payload whose `cwd` is inside W, Then:
  - it prints valid JSON in which `hookSpecificOutput.hookEventName` is `PostToolUse` and `hookSpecificOutput.additionalContext` holds the brief;
  - a second identical invocation prints nothing.
- **AC4.2** Given W has a `check_fail` or `text_conflict` cell and `--block` is set, When `crosscheck hook stop` receives a Stop payload:
  - with `stop_hook_active` false, Then it prints a JSON object with `"decision": "block"` and a `reason` that summarises the failing cells;
  - with `stop_hook_active` true, Then it prints nothing and exits 0.
- **AC4.3** Given `crosscheck mcp` is running, When a client calls `crosscheck_status` with a worktree path, Then the structured result lists exactly the cells that involve that worktree.
- **AC4.4** Every brief is at most 2,000 characters and contains no ANSI escape sequences or control characters other than newline.
- **AC4.5** Given agent W's base cell is `clean` and W's snapshot doesn't change, When base moves and W's base cell becomes `check_fail`, Then W gets a brief naming the old and new base commits. A base cell that fails after W's own snapshot changed produces no brief.

**F5. Dashboard, demo and landing**
- **AC5.1** Given no agents, When `crosscheck watch` starts, Then the TUI shows `No agent worktrees yet. Create one with: git worktree add ../feat-x -b feat-x`.
- **AC5.2** Given a state update, Then the TUI re-renders within 200 ms. Arrows and `hjkl` move the selection, `enter` toggles the detail panel, `r` requests a recheck and `q` quits.
- **AC5.3** Given agent T has no uncommitted changes, When `crosscheck land T` runs, Then:
  - a merge commit with parents (old base tip, T's tip) is created in the land lane;
  - the check passes on that commit;
  - the base branch moves to it only if base still equals the old tip.
- **AC5.4** Given base moves while land's check runs, Then land retries once against the new base. If base moves again, it exits 1 with `base moved twice while landing; run land again`.
- **AC5.5** Given the target has uncommitted changes, Then land exits 1 and lists the changed files.
- **AC5.6** Given base is checked out in a worktree:
  - when that worktree is clean, Then land advances it with `git merge --ff-only`;
  - when it's dirty, Then land exits 1 without moving anything.
- **AC5.7** Given target T has a `check_fail` cell with agent X, When land succeeds, Then it first prints a `note:` line naming X's branch, for example `note: feat-b fails when merged with feat-a; it will need changes after this lands`.
- **AC5.8** Given a clean machine with only git and a POSIX shell, When the user runs `crosscheck demo`, Then:
  - the feat-a × feat-b cell turns red within 30 s of the command starting;
  - the demo ends with both branches landed and every cell green.

### 3.2 Stretch (only after v1.0.0 ships)
- Speculative merge train: land several finished branches in one round.
- Delta debugging (ddmin) for more than 5 agents.
- A second all-in run for agents left out because of text conflicts (§6.4).
- overlayfs-backed lanes on Linux.
- A GitHub Action mode for cloud agents.
- Automatic installation of hook config.
- A web dashboard.
- An fsnotify fast path.
- A Homebrew tap, if it isn't done in Phase 10.

### 3.3 Non-goals
- No LLM calls.
- No automatic conflict resolution.
- The engine never writes to agent worktrees.
- No Windows support in v1.
- No PR or GitHub integration in v1.
- No remote or cloud agents in v1.

### 3.4 Cut line (if behind schedule)

Cut in this order, recording each cut in PROGRESS:

1. The `--block` Stop hook mode.
2. The MCP server (keep the hook and `status --json`).
3. Leave-one-out attribution (keep base cells and pair checks).
4. The TUI detail panel (keep the matrix).
5. Narration in `crosscheck demo` (keep the scripted timeline).
6. The `lockfiles`/`install` warm-dependency logic (always run the check without installs).

Never cut F1, the all-in check, the PostToolUse hook, `land`, or `crosscheck demo` itself.

## 4. Interfaces

### 4.1 CLI

```text
crosscheck init [--force]                         write .crosscheck.toml with detected defaults
crosscheck watch [--headless] [--once]            run the engine (TUI unless --headless)
crosscheck status [--json] [--worktree PATH]      print the current matrix from the state file
crosscheck brief --worktree PATH [--json]         print the latest brief for a worktree
crosscheck land WORKTREE-PATH|BRANCH [--dry-run]  land a finished branch onto base
crosscheck hook post-tool-use                     Claude Code PostToolUse hook (JSON on stdin and stdout)
crosscheck hook stop [--block]                    Claude Code Stop hook
crosscheck hooks print [--block]                  print settings.json, MCP and AGENTS.md snippets
crosscheck mcp                                    MCP server over stdio
crosscheck demo [--keep] [--headless]             scripted 30-second tour in a throwaway repo
crosscheck demo step NAME DIR                     one scripted step: setup, rename, use-old, commit-a, fix-b
crosscheck version
```

- **`watch --headless --once`:**
  1. Snapshot every agent immediately, with no debounce.
  2. Run every needed job to completion.
  3. Write the state file and exit 0.

  Tests, CI and scripts use it.
- **One watch per repository.** A second `watch` exits 3 with `crosscheck watch is already running for this repository`.
- **`status`:** without `--json` it prints the matrix as aligned text. If no `watch` holds the watch lock, it warns on stderr that no watch is running and says how old the results are, so stdout stays clean for scripts.
- **`brief --json`:** prints `{"found": bool, "brief": string, "created_at": string}`.
- **`init`:** refuses to overwrite an existing file (exit 1) unless `--force` is given. It prints `wrote .crosscheck.toml (detected: go)` (with the detected stack), then a `next:` line naming `crosscheck watch` and `crosscheck hooks print`.
- **Outside a git repository,** every command except `version`, `hook`, `mcp` and `demo` exits 3. `hook` always exits 0 (§4.3).
- `demo step` is hidden from usage text.

### 4.2 Configuration: `.crosscheck.toml` (committed in the user's repo)

```toml
# Branch that agents' work lands on.
base = "main"
# Must pass on merged code. Runs as: sh -c "<check>" inside a lane.
check = "go build ./... && go vet ./... && go test -short ./..."
# Optional dependency install, run in a lane when a lockfile changes.
install = ""
# Paths, relative to the repo root, whose content triggers install.
lockfiles = []
# Ignored paths kept in lanes between checks, such as node_modules.
keep = []
lanes = 1
debounce = "2s"
poll = "1s"
check_timeout = "5m"
max_attribution_checks = 10
flaky_retry = true
```

**Validation:**
- Durations parse with `time.ParseDuration`.
- `lanes` is between 1 and 8; `max_attribution_checks` is between 1 and 100.
- `check` is non-empty.
- Errors name the field and say what was expected, and the command exits 2.

**`init` detection,** first match wins:

| Repo file | `check` | Other settings |
|---|---|---|
| `go.mod` | `go build ./... && go vet ./... && go test -short ./...` | none |
| `pnpm-lock.yaml` | `pnpm -s tsc --noEmit` if `tsconfig.json` exists, else `pnpm -s test` | install `pnpm install --frozen-lockfile`, lockfiles `["pnpm-lock.yaml"]`, keep `["node_modules"]` |
| `package-lock.json` | `npx tsc --noEmit` if `tsconfig.json` exists, else `npm test --silent` | install `npm ci`, lockfiles `["package-lock.json"]`, keep `["node_modules"]` |
| `Cargo.toml` | `cargo check --all-targets` | keep `["target"]` |
| `pyproject.toml` | `python -m pytest -q -x` | none |
| none of these | `make test` | prints a warning |

**`base` detection,** first that works:
1. `git symbolic-ref --short refs/remotes/origin/HEAD`, with the `origin/` prefix removed.
2. The branch checked out in the main worktree.
3. `main`.

### 4.3 Claude Code hook protocol

**`hook post-tool-use`**
1. Read the hook JSON from stdin. Take `tool_input.file_path` when present, else `cwd`. Pick the agent whose worktree path is the longest prefix of it, using the state file's `worktrees`.
2. Deliver that agent's undelivered briefs (those with `seq` greater than its delivered marker), at most the 3 newest, joined by a blank line and oldest first. Print one line to stdout, then write the newest delivered `seq` to the marker. Example output:

```json
{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"Crosscheck: branch feat-b (worktree /home/me/app-feat-b) fails the project check when merged with branch feat-a.\nCheck: sh check.sh (exit 127)\nFirst lines of output:\n  bin/invoice.sh: 4: user_email: not found\nFiles feat-a changed: lib/user.sh, bin/welcome.sh\nRecent feat-a commits: none (uncommitted changes)\nThis message comes from the Crosscheck tool watching this repository."}}
```

**`hook stop [--block]`**
- With `--block`: if the agent has any `check_fail` or `text_conflict` cell, and the payload's `stop_hook_active` isn't `true`, print:

```json
{"decision":"block","reason":"Crosscheck: branch feat-b fails the project check when merged with branch feat-a. Details are available from: crosscheck brief --worktree /home/me/app-feat-b"}
```

- Otherwise print nothing.

**Both hooks** always exit 0 and never write to stderr. Errors go to the log file, so Crosscheck can never break an agent's session.

**`hooks print`** emits the snippets below.

The PostToolUse snippet for a user's `.claude/settings.json`:

```json
{
  "hooks": {
    "PostToolUse": [
      { "matcher": "*",
        "hooks": [ { "type": "command", "command": "crosscheck hook post-tool-use", "timeout": 10 } ] }
    ]
  }
}
```

The Stop snippet, added only with `--block`:

```json
{
  "hooks": {
    "Stop": [
      { "hooks": [ { "type": "command", "command": "crosscheck hook stop --block", "timeout": 10 } ] }
    ]
  }
}
```

It also prints two more things:
- the MCP registration command, `claude mcp add crosscheck -- crosscheck mcp`;
- one AGENTS.md paragraph telling other agents to run `crosscheck status --json --worktree "$PWD"` before they finish.

### 4.4 MCP server (`crosscheck mcp`, stdio, official Go SDK)

| Tool | Input | Output |
|---|---|---|
| `crosscheck_status` | `{"worktree": "<absolute path, optional>"}` | The state file's `base`, `all_in`, `cells` and `updated_at` (§4.6). `cells` is filtered to that worktree when one is given |
| `crosscheck_brief` | `{"worktree": "<absolute path>"}` | `{"found": bool, "brief": string, "created_at": string}`. Doesn't touch delivered markers |

**SDK usage:**
- Register tools with the generic `mcp.AddTool`.
- Handlers have the shape `func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error)`.
- Serve with `server.Run(ctx, &mcp.StdioTransport{})`.

### 4.5 TUI layout (`crosscheck watch`)

```text
crosscheck · base main@3f2a9c1 · 3 agents · all-in ✗ · 1 check running                ? help
              feat-a        feat-b        feat-c
feat-a        ✓ base        ✗ check       ✓
feat-b        ✗ check       ✓ base        ⚠ text
feat-c ↓      ✓             ⚠ text        ✓ base
── feat-a × feat-b · check failed 4s ago ───────────────────────────────────────
sh check.sh (exit 127)
bin/invoice.sh: 4: user_email: not found
feat-a changed: lib/user.sh, bin/welcome.sh · feat-b changed: bin/invoice.sh
── ←↑↓→/hjkl move · enter details · r recheck · L land row branch · q quit ──
```

**Cell glyphs:**

| Glyph | Colour | Kind |
|---|---|---|
| ✓ | green | clean |
| ✗ | red | check_fail |
| ⚠ | yellow | text_conflict |
| ⟳ | blue | checking |
| ⌛ | grey | stale |
| · | grey | unknown |
| `flaky?` | suffix | a flaky pass |

**Rules:**
- The diagonal shows each agent's base cell: its changes merged with base.
- `↓` after a branch name means that branch is behind base.
- Respect `NO_COLOR`.
- Before the first cycle finishes, show `Taking first snapshots`.
- Show engine errors in the footer, in red, one line, newest first.
- `L` (Shift+L) asks `Land feat-a into main? y/N` before doing anything. Plain `l` moves right.
- `r` rechecks the agents of the selected cell: both branches for a pair cell, one for a base cell.
- `?` toggles a help panel that lists the keys and glyphs.
- In `crosscheck demo`, a narration line sits above the footer.

### 4.6 State file: `<git-common-dir>/crosscheck/state.json`

The engine writes the file with mode 0600, atomically: write a temp file in the same directory, `fsync` it, then `rename`. The directory is mode 0700. Readers reject an unknown `version` with exit 3.

```json
{
  "version": 1,
  "updated_at": "2026-12-03T10:15:04Z",
  "base": { "name": "main", "sha": "3f2a9c1e5b7d" },
  "worktrees": [
    { "id": "a1b2c3d4", "path": "/home/me/app-feat-a", "branch": "feat-a", "head": "3f2a9c1",
      "snapshot": "77f0e1b", "gen": 7, "activity": "quiet", "behind": false },
    { "id": "e5f6a7b8", "path": "/home/me/app-feat-b", "branch": "feat-b", "head": "3f2a9c1",
      "snapshot": "b02c4d9", "gen": 4, "activity": "editing", "behind": false }
  ],
  "all_in": { "members": ["a1b2c3d4", "e5f6a7b8"], "result": "fail",
              "summary": "sh check.sh exited 127",
              "output_tail": "bin/invoice.sh: 4: user_email: not found\n",
              "updated_at": "2026-12-03T10:15:01Z" },
  "cells": [
    { "a": "a1b2c3d4", "b": "base", "kind": "clean", "files": ["bin/welcome.sh", "lib/user.sh"],
      "summary": "sh check.sh passed", "output_tail": "", "flaky": false,
      "updated_at": "2026-12-03T10:15:02Z" },
    { "a": "a1b2c3d4", "b": "e5f6a7b8", "kind": "check_fail",
      "files": ["bin/invoice.sh", "bin/welcome.sh", "lib/user.sh"],
      "summary": "sh check.sh exited 127",
      "output_tail": "bin/invoice.sh: 4: user_email: not found\n", "flaky": false,
      "updated_at": "2026-12-03T10:15:03Z" }
  ],
  "briefs": [
    { "seq": 12, "worktree": "e5f6a7b8", "created_at": "2026-12-03T10:15:03Z",
      "text": "Crosscheck: branch feat-b (worktree /home/me/app-feat-b) fails the project check when merged with branch feat-a.\nCheck: sh check.sh (exit 127)\nFirst lines of output:\n  bin/invoice.sh: 4: user_email: not found\nFiles feat-a changed: lib/user.sh, bin/welcome.sh\nRecent feat-a commits: none (uncommitted changes)\nThis message comes from the Crosscheck tool watching this repository." }
  ],
  "errors": []
}
```

**Identifiers**
- A worktree `id` is the first 8 hex characters of the SHA-256 of its absolute path.
- In a cell, `a` sorts before `b` by worktree path; `b` may be the literal `base`.

**Enumerations**
- `kind` is one of:
  - `clean`
  - `text_conflict`
  - `check_fail`
  - `checking`
  - `stale`: the result predates a newer snapshot or base, and a recheck is queued
  - `unknown`
- `all_in.result` is one of `pass`, `fail`, `checking` or `unknown`.

**Cell content**
- `files`: for `text_conflict`, the conflicted paths; for other kinds, the paths either side changed relative to base.
- `summary`: the check command (cut to 60 characters) followed by `passed`, by `exited` and the real exit code (for example `exited 127`), or by `timed out after 5m0s`.
- `output_tail` is at most 4 KiB after ANSI stripping.

**Limits:** keep the newest 50 briefs and the newest 20 errors.

**Delivered markers** live in `<git-common-dir>/crosscheck/delivered/<id>`. Each holds the last delivered `seq`, and only hooks write them (atomically). The engine never writes them, so hooks and the engine never contend for one file.

### 4.7 Demo (`crosscheck demo`)

**Startup**
1. Run the `setup` step (§12) in a new temp directory, and print its path.
2. Start the engine on `DIR/main` with the TUI. With `--headless`, print plain narration lines instead.

**Timeline.** Play the steps below, showing each narration line. "+3 s" means 3 s after the previous row.

| When | Action | Narration |
|---|---|---|
| start | none | `Two agents are working in their own worktrees: feat-a and feat-b.` |
| +3 s | `rename` | `feat-a renames user_email to user_primary_email and updates its callers.` |
| +6 s | `use-old` | `feat-b adds bin/invoice.sh, which still calls user_email. git sees no conflict.` |
| feat-a × feat-b turns red | select that cell; open details showing feat-b's brief | `Merged, they fail. feat-b gets this brief on its next tool call.` |
| +6 s | `commit-a`, then land feat-a | `feat-a lands. main stays green.` |
| feat-b's base cell turns red | none | `main moved, so feat-b now fails against it, and its agent is told why.` |
| +6 s | `fix-b` | `feat-b rebases onto main and switches to user_primary_email.` |
| every cell green | land feat-b | `feat-b lands. main is green, and nobody merged a broken build.` |
| end | none | `Demo finished. Press q to quit. In your own repo: crosscheck init, then crosscheck watch.` |

**Failure and cleanup**
- A wait longer than 30 s ends the demo with exit 1 and an error naming the step.
- On exit, delete the temp directory unless `--keep` is set.

## 5. Architecture

```mermaid
flowchart LR
  subgraph Agents
    W1[worktree feat-a]
    W2[worktree feat-b]
  end
  W1 -->|status, temp index| SNAP[gitx: snapshot]
  W2 -->|status, temp index| SNAP
  SNAP --> SCHED[engine: scheduler]
  SCHED -->|merge-tree| MERGE[gitx: merge simulation]
  SCHED -->|jobs| LANES[lane: check runner]
  LANES -->|results| SCHED
  SCHED -->|atomic write| STATE[(state.json)]
  STATE --> TUI[tui]
  STATE --> HOOK[hook]
  STATE --> MCP[mcpserver]
  HOOK -->|additionalContext| W2
  LAND[engine: land] --> LANES
  LAND -->|CAS update-ref or ff-only merge| BASE[(base branch)]
```

### 5.1 Components
- **`gitx`:** the only package that runs git. It handles the safe environment, version check, parsing, snapshots, merge-tree, commit-tree, merge-base and CAS ref updates. It also exports `Command`, used to build repositories in `testutil` and `demo`.
- **`config`:** loads, validates and detects `.crosscheck.toml`.
- **`state`:** the types in §4.6, the atomic store, briefs and delivered markers.
- **`lane`:** lane lifecycle and locks; checkout and clean with keep paths; installs when a lockfile changes; and the process runner, with process groups, timeouts and output capture.
- **`engine`:** watchers, quiet detection, snapshot scheduling, generations, merges, the job queue, attribution, briefs and landing.
- **`hook`, `mcpserver`, `tui`:** views of state. The TUI can also ask the engine to recheck or land.
- **`demo`:** the scripted scenario and the `crosscheck demo` director.
- **`cli`:** flag parsing and wiring.

### 5.2 Key Go interfaces

```go
// internal/gitx
func Open(ctx context.Context, dir string) (*Repo, error) // checks git >= 2.38, finds the common dir
func Command(ctx context.Context, dir string, env []string, args ...string) (string, error)
func (r *Repo) Worktrees(ctx context.Context) ([]Worktree, error)
func (r *Repo) Status(ctx context.Context, wt string) ([]StatusEntry, error)
func (r *Repo) Fingerprint(ctx context.Context, wt string) (string, error)
func (r *Repo) Snapshot(ctx context.Context, wt Worktree, msg string) (sha string, err error)
func (r *Repo) MergeTree(ctx context.Context, ours, theirs string) (MergeResult, error)
func (r *Repo) CommitTree(ctx context.Context, tree string, parents []string, msg string) (string, error)
func (r *Repo) MergeBase(ctx context.Context, a, b string) (string, error)
func (r *Repo) UpdateRefCAS(ctx context.Context, ref, newSHA, oldSHA string) error // returns ErrRefMoved

// internal/lane
type Runner interface {
	Run(ctx context.Context, lane string, commit string) (Result, error) // lane is "1".."8" or "land"
}
type Result struct {
	Passed   bool
	ExitCode int
	Output   string // last 64 KiB, ANSI stripped
	Duration time.Duration
	TimedOut bool
}

// internal/engine
func New(cfg config.Config, repo *gitx.Repo, store *state.Store, runner lane.Runner, log *slog.Logger) *Engine
func (e *Engine) Run(ctx context.Context) error  // long-running loop (watch)
func (e *Engine) Tick(ctx context.Context) error // one synchronous cycle to quiescence (--once, tests)
func (e *Engine) Subscribe() <-chan state.State  // a copy of the state after each write
func (e *Engine) Recheck(ids ...string)          // re-snapshot these agents and re-run their jobs
func (e *Engine) Land(ctx context.Context, target string, dryRun bool) (LandResult, error)

// internal/cli
type IO struct {
	In       io.Reader
	Out, Err io.Writer
}
type BuildInfo struct{ Version, Commit, Date string }
func Run(ctx context.Context, args []string, stdio IO, build BuildInfo) int
```

### 5.3 Concurrency model and locks
- **Watchers:** one goroutine per agent polls the fingerprint every `poll` and sends `changed` and `quiet` events to the scheduler. Watchers depend on a small `Fingerprinter` interface, so tests can fake it.
- **Scheduler:** a single goroutine owns all engine state. It applies events, decides jobs, cancels stale ones and writes the state file. Nothing else mutates engine state, so it needs no mutexes.
- **Workers:** a pool of `lanes` goroutines runs jobs. Each job has its own `context.Context`, and its process group is killed on cancel.
- **Subscribers:** get a copy of the state after each write, through a non-blocking send. A slow subscriber skips to the next state and never stalls the scheduler.
- **Locks:** `flock` locks on files under `<git-common-dir>/crosscheck/`, released automatically if the process dies.

  | Lock file | Purpose |
  |---|---|
  | `watch.lock` | one `watch` per repository |
  | `lanes/<name>.lock` | one user per lane |
  | `land.lock` | one land at a time, whether from the CLI or the TUI |

### 5.4 Startup state
On start, the engine loads the existing state file (when its version matches) as the previous state. Brief `seq` numbers continue from it, and transitions (§6.7) are judged against it. That's what makes separate `--once` runs produce briefs.

## 6. Algorithms

### 6.1 Discovery
Every `poll`, run `git worktree list --porcelain -z`. Agents are all worktrees, main or linked, except:
- bare and prunable entries;
- paths under the lanes directory;
- any worktree with base checked out (usually the main worktree).

Label each agent by its branch, or by its short HEAD SHA when HEAD is detached.

### 6.2 Fingerprint and quiet detection
1. Run `git status --porcelain=v2 -z --untracked-files=all` in the worktree.
2. The fingerprint is SHA-256 over the worktree's HEAD SHA, plus each changed path with its `os.Lstat` size and modification time in nanoseconds, sorted by path.
3. If the fingerprint changed since the last poll, set activity to `editing` and reset the quiet timer.
4. Once it has been unchanged for `debounce`, and differs from the fingerprint at the last snapshot, take a snapshot.

### 6.3 Snapshot
1. A clean worktree's snapshot is its HEAD.
2. Otherwise, work with `GIT_INDEX_FILE=<git-common-dir>/crosscheck/index/<id>`:
   1. Copy the worktree's index file (found with `git rev-parse --git-path index`) to that path. Reading it is safe because git replaces the index atomically. If the copy fails or git rejects it, start from `git read-tree HEAD` instead. That fallback is slower, because git must re-hash every file.
   2. Run `git add -A` in the worktree directory.
   3. Run `git write-tree`.
   4. Run `git commit-tree <tree> -p <HEAD> -m "crosscheck snapshot <branch>"`.
3. Author and committer are `crosscheck <crosscheck@localhost>`, set through `GIT_AUTHOR_*` and `GIT_COMMITTER_*`, so no user git config is needed.
   - Both dates are fixed with `GIT_AUTHOR_DATE` and `GIT_COMMITTER_DATE` set to `2000-01-01T00:00:00Z`.
   - So the same content always produces the same snapshot SHA, even across processes. "Snapshot unchanged" (§6.7) and memoization (§6.6) rely on that.
   - Merge commits built for checks (§6.4) use the same identity and dates.
4. `git update-ref refs/crosscheck/snapshots/<id> <commit>` keeps the commit safe from garbage collection.
5. Recompute the fingerprint. If it differs from the one taken before the snapshot, discard the result and wait for the next quiet period.

### 6.4 Merge construction
1. Order agents by worktree path.
2. **Pair conflicts:** run `git merge-tree --write-tree --name-only --no-messages -z Si Sj` for every pair. Exit 1 means a text conflict, and the conflicted paths follow the tree ID.
3. **Base cells:** do the same with (base, Si).
4. **All-in:**
   1. Start with M = base.
   2. For each Si in order, skip it if it conflicts with base or with a member already included.
   3. Otherwise run merge-tree(M, Si). If that conflicts, skip Si.
   4. Otherwise set M = `commit-tree(tree, -p M, -p Si)`.
5. The result is the all-in commit and its member list. Clean base and pair merges become commits the same way, ready for checks.

**Known limitation.** An agent left out of the all-in because of a text conflict still gets its base cell checked. Its other pairs stay `unknown` until the conflict is resolved; a second all-in run for them is a stretch goal.

### 6.5 Jobs, priorities and cancellation
**Steady-state cost:** one all-in check, plus one base check per changed agent. Pair checks run only during attribution (§6.6). When the all-in passes, every pair among its members is `clean`.

**Job kinds,** in priority order: `all-in`, `base` (base merged with Si), `subset` (attribution). Land runs outside the queue, in the land lane.

**Generations:** each job records its members' generations and the base SHA. A change to any member's generation, or to base, cancels the job's context, and a cancelled job's result is discarded.

**Lane execution,** holding the lane's lock:
1. `git -C <lane> checkout --force --detach <commit>`.
2. `git -C <lane> clean -ffdx`, with `-e <path>` for each `keep` entry.
3. Hash the lockfiles at that commit (read with `git show <commit>:<path>`). If the hash differs from the lane's last value, run `install`.
4. Run `sh -c "<check>"` with environment `CROSSCHECK=1`, `CROSSCHECK_LANE=<name>` and `CI=1`, under `check_timeout`.

Lanes are created with `git worktree add --detach`, then locked with `git worktree lock --reason "crosscheck lane"`.

**Processes:**
- Every check and install runs with `Setpgid: true`.
- On cancel or timeout, send SIGTERM to the group, then SIGKILL after 2 s.
- `cmd.WaitDelay` is set, so a child holding the output pipe can't hang `Wait`.

**Output capture:** combined stdout and stderr go into a 64 KiB ring buffer, with ANSI stripped.

**Flaky retry:** with `flaky_retry`, a failing check runs once more immediately. A pass on the retry counts as a pass with `flaky: true`.

### 6.6 Attribution (after an all-in failure)

**Assumption:** if a set of branches passes the check, every subset passes too. Delta debugging relies on the same assumption, and it holds for typical build, type and test breakage. When it doesn't hold, Crosscheck can miss a failing pair, but it never reports a pair it didn't see fail.

1. Take every member's base cell, reusing finished results and running missing ones. Members whose base cell fails are left out. Their own work is broken, which the diagonal already shows, so it mustn't produce briefs for other agents.
2. Let P be the remaining members. If P has fewer than 2 members, stop.
3. If P is smaller than the all-in member set, check all-in(P). If it passes, stop: the failure came from the members left out.
4. If P has exactly 2 members, the failing all-in check for P makes that pair `check_fail`. Stop.
5. **Leave-one-out:** for each i in P, check all-in(P without i). A pass implicates i, and marks every pair inside that set `clean`.
6. **Pair checks:** check each pair not yet marked, in this order:
   1. pairs of two implicated members;
   2. pairs of an implicated member and any other;
   3. the rest.

   A failing pair becomes `check_fail` and a passing pair becomes `clean`.
7. If no pair fails, P's unmarked pairs stay `unknown`, with summary `fails only when 3 or more branches are merged`. `all_in` keeps the failure, the TUI header shows `all-in ✗`, and no briefs are sent.
8. **Budget:** count every new check run after the all-in failure. When the count reaches `max_attribution_checks`, stop and mark the remaining pairs `unknown`, with summary `attribution budget exhausted`.
9. Results are memoized by (base SHA, sorted member snapshot SHAs), so a set that has already been checked is never re-run.

### 6.7 Briefs

**Principles**
- Briefs state facts and never tell the model what to do. Text injected into an agent's context shouldn't act as instructions, and the agent is better placed to decide the fix.
- Briefs come from changes in cells, judged against the previous state, including the state loaded at startup (§5.4). A failure that persists never repeats a brief.

| Change | Who gets a brief |
|---|---|
| Pair (A, B) becomes `check_fail` | A and B, each naming the other branch |
| Pair (A, B) becomes `text_conflict` | A and B |
| W's base cell goes from `clean` to `check_fail` or `text_conflict` while W's snapshot is unchanged | W, because base moved under it |
| W's base cell fails after W's own snapshot changed | Nobody: an agent's unfinished work often fails, and the dashboard shows it |

**Formatting**
- Values are sanitized and truncated.
- "First lines of output" are the first 10 non-empty lines, each cut to 200 characters.
- "Recent commits" are up to 3 subjects from `git log --format=%s <merge-base>..<head>`, or `none (uncommitted changes)`.

**Pair check failure** (sent to feat-b):

```text
Crosscheck: branch feat-b (worktree /home/me/app-feat-b) fails the project check when merged with branch feat-a.
Check: sh check.sh (exit 127)
First lines of output:
  bin/invoice.sh: 4: user_email: not found
Files feat-a changed: lib/user.sh, bin/welcome.sh
Recent feat-a commits: none (uncommitted changes)
This message comes from the Crosscheck tool watching this repository.
```

**Text conflict** (sent to feat-b):

```text
Crosscheck: changes in branch feat-b (worktree /home/me/app-feat-b) conflict with branch feat-c in: lib/user.sh
This message comes from the Crosscheck tool watching this repository.
```

**Base moved** (sent to feat-b):

```text
Crosscheck: branch feat-b (worktree /home/me/app-feat-b) now fails the project check when merged with main.
main moved from 3f2a9c1 to 8d41e02. New commits on main: "Merge branch 'feat-a' (crosscheck land)"
Check: sh check.sh (exit 127)
First lines of output:
  bin/invoice.sh: 4: user_email: not found
This message comes from the Crosscheck tool watching this repository.
```

### 6.8 Landing
1. **Lock and resolve.** Take `land.lock`. Resolve the target by worktree path or branch name. A branch with no worktree has nothing uncommitted.
2. **Refuse dirty targets.** If the target worktree has uncommitted changes, list them and exit 1 (AC5.5).
3. **Print notes.** For each `check_fail` cell the target has with another agent in the current state, print a `note:` line (AC5.7).
4. **Merge and check in the land lane** (`lanes/land`):
   1. `git checkout --force --detach <base tip>`
   2. `git merge --no-ff --no-edit -m "Merge branch 'feat-a' (crosscheck land)" <target tip>`, with the real branch name. This merge uses the user's own git identity.
   3. Run the check.
5. **Move base** when the check passes:
   - If base isn't checked out anywhere, run `git update-ref refs/heads/<base> <new> <old>`. git reporting that the ref moved means `ErrRefMoved`.
   - If base is checked out in a clean worktree, run `git -C <that worktree> merge --ff-only <new>`.
   - If that worktree is dirty, refuse and exit 1 (AC5.6).
6. **Retry once.** On `ErrRefMoved`, or a fast-forward that fails because base advanced, redo steps 4–5 against the new base. A second move exits 1 (AC5.4).
7. **Report.** Print `landed feat-a into main at 8d41e02`, with the real branch, base and short SHA.

`--dry-run` stops after the check and prints what would happen.

## 7. Error handling, security, performance

**Errors**
- Typed sentinels: `gitx.ErrGitTooOld`, `gitx.ErrNotARepo`, `gitx.ErrRefMoved`, `engine.ErrDirtyWorktree`, `engine.ErrBaseMovedTwice`, `engine.ErrWatchRunning`, `config.ErrInvalid`.
- Git errors carry the subcommand and trimmed stderr.
- Per-worktree failures, such as a worktree deleted mid-cycle, become entries in `errors`, and the engine keeps running.
- The CLI maps sentinels to exit codes (§4.1).

**Security**
- Crosscheck runs only the `check` and `install` commands from `.crosscheck.toml`. That's the same trust as running `make test` in the repo, and the README says so.
- It makes no network calls.
- The state directory is mode 0700; its files are 0600.
- Brief text is sanitized (§6.7). Hooks never echo stdin back.

**Performance targets.** Measure them in the Phase 1 benchmarks and again in Phase 10; the README reports the actuals.

| Measure | Target |
|---|---|
| Snapshot, repo of ≤ 10,000 files with a warm index | ≤ 300 ms |
| merge-tree per pair | ≤ 150 ms |
| Last edit to a red pair cell, 2 agents, `lanes = 1` | ≤ debounce + 3 × check duration + 1 s |
| RSS with 8 agents | ≤ 100 MB |
| TUI redraws | ≤ 10 per second |
| `crosscheck demo`, start to red cell | ≤ 30 s |

## 8. Stack and repository layout

### 8.1 Stack (versions confirmed current on Nov 29, 2026)

| Choice | Why | Rejected alternative |
|---|---|---|
| Go 1.27 toolchain; `go.mod` declares `go 1.26.0`; CI tests 1.26.x and 1.27.x | One static binary. Goroutines and `context` fit the watcher and scheduler design. Works on both supported Go releases | Rust: slower agent iteration, harder to review |
| git CLI 2.38+ for every repository operation | git is the reference implementation, and `merge-tree --write-tree` merges in memory (ADR 0001) | go-git (no merge-tree equivalent), libgit2 (cgo) |
| stdlib `flag` | Zero dependencies and easy to read (ADR 0002) | cobra |
| `charm.land/bubbletea/v2` (v2.1.x), `charm.land/lipgloss/v2`, `charm.land/bubbles/v2` | The standard Go TUI stack; Elm-style updates are easy to test | tview |
| `github.com/modelcontextprotocol/go-sdk` v1.7.x | The official MCP SDK, with typed tools | mark3labs/mcp-go |
| `github.com/BurntSushi/toml` v1 | Small and stable; config files can have comments | YAML (indentation traps) |
| `log/slog`, `testing`, `testing/synctest` | Standard library; deterministic timer tests | testify |
| golangci-lint v2.15.0 (Go 1.27 support since v2.13) | One config for linters and formatters | golangci-lint v1 (unsupported) |
| GitHub Actions: `actions/checkout@v6`, `actions/setup-go@v6`, `golangci/golangci-lint-action@v9`, `goreleaser/goreleaser-action@v7` | Current majors on the Node 24 runtime | Older majors on deprecated Node 20 |
| GoReleaser v2 | Reproducible multi-platform releases | Manual releases |

### 8.2 Layout

```text
cmd/crosscheck/main.go        thin main: signal context, build info, cli.Run, os.Exit
internal/cli/                 subcommands, flags, exit codes
internal/config/              load, validate, detect
internal/gitx/                git runner and plumbing
internal/state/               types, atomic store, briefs, delivered markers
internal/lane/                lanes, locks and the process runner
internal/engine/              watchers, scheduler, merges, jobs, attribution, briefs, land
internal/hook/                Claude Code hook I/O
internal/mcpserver/           MCP tools
internal/tui/                 Bubble Tea v2 dashboard
internal/demo/                scripted scenario steps and the demo director
internal/testutil/            temp-repo builders for tests
internal/e2e/                 end-to-end test (SPEC §12)
demo/crosscheck.tape          VHS script for the README GIF
docs/                         SPEC, PLAN, PROGRESS, adr/, crosscheck.gif
.github/workflows/            ci.yml, release.yml
.github/ISSUE_TEMPLATE/       bug and feature forms; pull_request_template.md beside it
.golangci.yml  .goreleaser.yaml  Makefile  README.md  LICENSE  CONTRIBUTING.md  CHANGELOG.md  SECURITY.md
```

## 9. Quality system

### 9.1 Tests

| Kind | What it covers |
|---|---|
| Unit | Pure logic: config, parsing, attribution with a fake `lane.Runner`, brief rendering, sanitizing |
| Integration | Real git in temp repos: `gitx`, `lane`, engine cycles, landing |
| Golden files | TUI views rendered at 100×30, and `status` text output. Refresh them with `go test ./... -update` (a test flag) |
| End-to-end | The SPEC §12 flow in `internal/e2e`, run against the built binary |

`internal/testutil` sets these variables, so tests never read the developer's git config, and the e2e test passes the same environment to the binary:
- `GIT_AUTHOR_NAME`, `GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME`, `GIT_COMMITTER_EMAIL`
- `GIT_CONFIG_GLOBAL=/dev/null`
- `GIT_CONFIG_NOSYSTEM=1`

### 9.2 `.golangci.yml` (golangci-lint v2 schema)

```yaml
version: "2"
linters:
  default: standard
  enable:
    - errorlint
    - gocritic
    - gosec
    - misspell
    - noctx
    - unconvert
    - unparam
  settings:
    gosec:
      excludes:
        - G204 # Crosscheck runs git and the user's configured check command on purpose.
        - G304 # File paths come from the repository layout or the user's own config.
formatters:
  enable:
    - gofumpt
    - goimports
```

### 9.3 `Makefile` (recipe lines must start with a tab)

```make
GOLANGCI_LINT_VERSION := v2.15.0
# Relative, because make splits words on spaces and a checkout path can contain them.
TOOLS := bin/tools
GOLANGCI_LINT := $(TOOLS)/golangci-lint

.PHONY: tools build test vet lint fmt check e2e

# Always reinstalls, so a version bump takes effect.
tools:
	GOBIN="$(CURDIR)/$(TOOLS)" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

# Installs on first use.
$(GOLANGCI_LINT):
	$(MAKE) tools

build:
	go build -o bin/crosscheck ./cmd/crosscheck

test:
	go test -race ./...

vet:
	go vet ./...

lint: $(GOLANGCI_LINT)
	$(GOLANGCI_LINT) run

fmt: $(GOLANGCI_LINT)
	$(GOLANGCI_LINT) fmt

check: vet lint test

e2e:
	go test ./internal/e2e -count=1 -v
```

### 9.4 `.github/workflows/ci.yml`

```yaml
name: ci
on:
  push:
    branches: [main]
  pull_request:
permissions:
  contents: read
jobs:
  lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v6
      - uses: actions/setup-go@v6
        with:
          go-version: "1.27.x"
      - uses: golangci/golangci-lint-action@v9
        with:
          version: v2.15.0
  test:
    runs-on: ubuntu-latest
    strategy:
      matrix:
        go: ["1.26.x", "1.27.x"]
    steps:
      - uses: actions/checkout@v6
      - uses: actions/setup-go@v6
        with:
          go-version: ${{ matrix.go }}
      - run: git --version
      - run: go vet ./...
      - run: go test -race -count=1 ./...
      - run: go build -o bin/crosscheck ./cmd/crosscheck
  ci:
    if: always()
    needs: [lint, test]
    runs-on: ubuntu-latest
    steps:
      - run: test "${{ needs.lint.result }}" = "success" && test "${{ needs.test.result }}" = "success"
```

Branch protection on main requires the `ci` check (Phase 0).

### 9.5 Release

`.github/workflows/release.yml`:

```yaml
name: release
on:
  push:
    tags: ["v*"]
permissions:
  contents: write
jobs:
  goreleaser:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v6
        with:
          fetch-depth: 0
      - uses: actions/setup-go@v6
        with:
          go-version: "1.27.x"
      - uses: goreleaser/goreleaser-action@v7
        with:
          distribution: goreleaser
          version: "~> v2"
          args: release --clean
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
```

`.goreleaser.yaml`:

```yaml
version: 2
project_name: crosscheck
builds:
  - main: ./cmd/crosscheck
    env:
      - CGO_ENABLED=0
    goos: [linux, darwin]
    goarch: [amd64, arm64]
    ldflags:
      - -s -w -X main.version={{.Version}} -X main.commit={{.ShortCommit}} -X main.date={{.Date}}
archives:
  - formats: [tar.gz]
    name_template: "{{ .ProjectName }}_{{ .Os }}_{{ .Arch }}"
    files:
      - LICENSE
      - README.md
checksum:
  name_template: checksums.txt
changelog:
  use: github
  groups:
    - title: Features
      regexp: '^.*?feat(\([[:word:]]+\))??!?:.+$'
      order: 0
    - title: Fixes
      regexp: '^.*?fix(\([[:word:]]+\))??!?:.+$'
      order: 1
    - title: Other
      order: 999
```

Two follow-ups:
- `goreleaser check` must pass. If it flags a deprecated key, follow its message.
- `CHANGELOG.md` follows Keep a Changelog, and every phase that changes behaviour updates it.

### 9.6 Docs
- **README:** pitch, demo GIF, 60-second quickstart, how it works (with the Mermaid diagram from §5), configuration, agent integration, limitations, security note, measured performance, roadmap.
- **CONTRIBUTING:** setup, `make check`, commit rules and the PR flow.
- **ADRs** in `docs/adr/`:
  - 0001: the git CLI
  - 0002: stdlib `flag`
  - 0003: file-based state
  - 0004: lanes as worktrees
  - 0005: landing with merge commits

## 10. Distribution

**Release binary (one step):**

```bash
mkdir -p ~/.local/bin && curl -fsSL https://github.com/nahoomg/crosscheck/releases/latest/download/crosscheck_linux_amd64.tar.gz | tar -xz -C ~/.local/bin crosscheck
```

**With a Go toolchain:**

```bash
go install github.com/nahoomg/crosscheck/cmd/crosscheck@latest
```

**Then:**

```bash
crosscheck demo
```

**Homebrew:** not in v1 (§11). A tap stays on the stretch list (§3.2).

The GitHub owner is `nahoomg` (§11).

## 11. Decisions (resolved 2026-11-30)
1. **Product name:** `crosscheck`. Whether the name is free on GitHub is checked when the repo is created (see 2).
2. **GitHub owner and visibility:** owner `nahoomg`, module path `github.com/nahoomg/crosscheck`, and the repo will be public. The human chose to build locally first. Creating the repo, opening PRs, running CI and protecting main wait until the human asks. Until then, each phase branch is merged into local main with `git merge --no-ff`, which matches GitHub's **Create a merge commit**.
3. **Homebrew tap:** not in v1.
4. **Default lanes:** `lanes = 1`, so concurrent checks never fight over ports or caches. Users opt in to more.

### 11.1 Clarifications found while reading the spec
- **TUI keys.** `l` can't both move right (AC5.2) and land (§4.5). It moves right; `L` (Shift+L) lands. `r` rechecks the selected cell's agents, and `?` toggles a help panel (§4.5).
- **Makefile paths.** The local checkout's path contains a space, and make splits words on spaces. §9.3 uses a relative tools path and quotes `GOBIN`, which behaves the same in CI.
- **Missing config.** `watch` and `land` need `.crosscheck.toml`. Without it they exit 2 and point to `crosscheck init`, because Crosscheck only runs commands from that file (§7).
- **Cell summaries for kinds without a check.** `text_conflict`: `text conflict in <files>`. `unknown`: why there's no result, for example `not checked: feat-c was left out of the all-in merge`.
- **Errors in state.** Each `errors` entry is `{"at": "<RFC 3339>", "message": "<text>"}`, oldest first.
- **Base cell, behind.** `behind` compares the agent's HEAD with the base tip (`git merge-base --is-ancestor`), as AC2.3 says. The snapshot isn't involved.

## 12. End-to-end verification scenario (proves the MVP)

### 12.1 The demo repository

`crosscheck demo step setup DIR` creates `DIR/main`: a git repository on branch `main`, with repo-local `user.name = Crosscheck Demo` and `user.email = demo@crosscheck.invalid`. It commits the files below, then adds linked worktrees `DIR/feat-a` and `DIR/feat-b` on new branches `feat-a` and `feat-b`.

`lib/user.sh`:

```sh
user_email() {
  printf '%s\n' "ada@example.com"
}
```

`bin/welcome.sh`:

```sh
#!/bin/sh
set -eu
. "$(dirname "$0")/../lib/user.sh"
email="$(user_email)"
printf 'Welcome, %s\n' "$email"
```

`check.sh`:

```sh
#!/bin/sh
# Runs every script in bin/ and stops at the first failure.
set -eu
for f in bin/*.sh; do
  sh "$f" >/dev/null
done
echo "all scripts ran"
```

`.crosscheck.toml`:

```toml
base = "main"
check = "sh check.sh"
debounce = "1s"
poll = "250ms"
```

### 12.2 Steps
- **`rename DIR`:** in `DIR/feat-a`, rename the function in `lib/user.sh` to `user_primary_email`, and change line 4 of `bin/welcome.sh` to `email="$(user_primary_email)"`. Leave the changes uncommitted.
- **`use-old DIR`:** in `DIR/feat-b`, add this uncommitted file, `bin/invoice.sh`:

  ```sh
  #!/bin/sh
  set -eu
  . "$(dirname "$0")/../lib/user.sh"
  email="$(user_email)"
  printf 'Invoice sent to %s\n' "$email"
  ```

- **`commit-a DIR`:** in `DIR/feat-a`, run `git add -A` and commit with message `Rename user_email to user_primary_email`.
- **`fix-b DIR`:** in `DIR/feat-b`:
  1. Commit `bin/invoice.sh` with message `Add invoice script`.
  2. Run `git rebase main`.
  3. Change line 4 of `bin/invoice.sh` to `email="$(user_primary_email)"`.
  4. Commit with message `Use user_primary_email`.

**What failure looks like.** Merged, feat-a and feat-b fail with exit 127. Ubuntu's `sh` (dash) prints `bin/invoice.sh: 4: user_email: not found`. With bash as `sh`, as on macOS, the text is `bin/invoice.sh: line 4: user_email: command not found`. Tests assert only that the output contains `user_email`.

### 12.3 Main flow

```bash
make build
CC="$PWD/bin/crosscheck"
D="$(mktemp -d)"
"$CC" demo step setup "$D"
cd "$D/main"
```

| # | Command | Expected |
|---|---|---|
| 1 | `"$CC" watch --headless --once && "$CC" status` | Exit 0. Rows feat-a and feat-b, and every cell ✓ |
| 2 | `"$CC" demo step rename "$D" && "$CC" demo step use-old "$D" && git -C "$D/feat-b" status --short` | `?? bin/invoice.sh` |
| 3 | `"$CC" watch --headless --once && "$CC" status --json \| jq -r '.cells[] \| select(.kind=="check_fail") \| "\(.a) \(.b) \(.output_tail)"'` | Exactly one failing cell, feat-a × feat-b, whose output contains `user_email` |
| 4 | `printf '{"hook_event_name":"PostToolUse","cwd":"%s/feat-b","tool_name":"Edit","tool_input":{}}' "$D" \| "$CC" hook post-tool-use \| jq -r .hookSpecificOutput.additionalContext` | A brief naming feat-a and quoting the `user_email` error. Running the same command again prints nothing |
| 5 | `"$CC" demo step commit-a "$D" && "$CC" land feat-a` | `note: feat-b fails when merged with feat-a; it will need changes after this lands`, then `landed feat-a into main at` and a short SHA |
| 6 | `"$CC" watch --headless --once && "$CC" status --json \| jq -r '.cells[] \| select(.b=="base" and .kind=="check_fail") \| .a'` | feat-b's worktree id. Step 4's hook command now prints a brief saying main moved |
| 7 | `"$CC" demo step fix-b "$D" && "$CC" watch --headless --once && "$CC" status` | Every cell ✓ |
| 8 | `"$CC" land feat-b && sh check.sh` | `landed feat-b into main at` and a short SHA, then `all scripts ran` |

`internal/e2e` automates exactly these steps, and `crosscheck demo` plays the same steps on a timer (§4.7).
