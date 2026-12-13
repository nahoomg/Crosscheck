# Crosscheck

[![CI](https://github.com/nahoomg/crosscheck/actions/workflows/ci.yml/badge.svg)](https://github.com/nahoomg/crosscheck/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/nahoomg/crosscheck)](https://github.com/nahoomg/crosscheck/releases/latest)
[![Go](https://img.shields.io/github/go-mod/go-version/nahoomg/crosscheck)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

**Continuous integration for parallel coding agents.** Crosscheck merges your agents' uncommitted work in memory, runs your project's own check on the result, and tells the agents whose changes break each other while they're still working. A finished branch lands only when its merge passes.

![crosscheck demo: two agents' branches merge cleanly in git but fail the build together; the dashboard cell turns red and the affected agent is told why](docs/crosscheck.gif)

## Why

Worktrees keep agents from overwriting each other's files, and that's exactly why integration problems hide until merge time. Agent A renames a function and updates its callers; agent B adds a new call to the old name. git sees no conflict, because they touched different files, yet the merge doesn't build. Crosscheck catches that within seconds, while both agents can still adapt.

- **Read-only.** Snapshots go through a temporary index. Your agents' files, indexes and branches are never touched.
- **Your own check.** It runs the build and tests you already have, on the merged code, in scratch worktrees.
- **Names the pair.** When everyone's work fails together, it narrows the failure down to the pairs of branches that fail.
- **Tells the agents.** Briefs reach Claude Code through a hook or MCP, and any other agent through `crosscheck status --json`.
- **Keeps main green.** `crosscheck land` merges a branch only after that exact merge passes the check.
- **Local.** One Go binary for Linux and macOS. No network calls, no LLM calls, no account.

## Install

Crosscheck runs on Linux and macOS, amd64 and arm64, and needs git 2.38 or later.

```bash
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/')
mkdir -p ~/.local/bin
curl -fsSL "https://github.com/nahoomg/crosscheck/releases/latest/download/crosscheck_${os}_${arch}.tar.gz" | tar -xz -C ~/.local/bin crosscheck
```

Make sure `~/.local/bin` is on your `PATH`. Each release lists SHA-256 checksums in `checksums.txt`.

Or build it with Go 1.26 or later:

```bash
go install github.com/nahoomg/crosscheck/cmd/crosscheck@latest
```

## Quick start

See the whole loop first, in a throwaway repository. It needs nothing but git and takes about 30 seconds:

```bash
crosscheck demo
```

Then, in your own repository:

```bash
crosscheck init          # writes .crosscheck.toml with a detected check
crosscheck watch         # the dashboard; leave it running
crosscheck hooks print   # snippets that connect Claude Code and other agents
```

Crosscheck treats every worktree of the repository as an agent, except the one where the base branch is checked out. Give each agent its own worktree:

```bash
git worktree add ../feat-a -b feat-a
```

When an agent's branch is finished, land it. Add `--dry-run` to see what would happen first:

```bash
crosscheck land feat-a
```

## How it works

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

1. **Watches.** Every agent worktree is polled. Once its files have been quiet for the debounce time, its uncommitted state, untracked files included, is recorded as a private commit through a temporary index. The agent's files, index and branch are never touched.
2. **Checks.** The snapshots are merged in memory with `git merge-tree`: every pair, each agent with base, and everyone together ("all-in"). Your check command runs on the merged code in lanes, scratch worktrees under `.git/crosscheck/lanes/`, where dependency directories stay warm between checks. A check whose inputs change is stopped, process group and all.
3. **Finds the culprit.** When the all-in merge fails, Crosscheck checks smaller sets (leave one out, then pairs, most suspicious first) to find the pairs of branches that fail together, within a budget, without repeating a set.
4. **Tells.** Each affected agent gets a short, factual brief: a Claude Code hook adds it to the agent's context on its next tool call, an MCP tool serves it on request, and `crosscheck status --json` covers every other agent.
5. **Lands.** `crosscheck land` merges a finished branch into base only after that exact merge passes the check, then moves base with a compare-and-swap, so main stays green while branches land one at a time.

### The dashboard

```text
crosscheck · base main@3f2a9c1 · 3 agents · all-in ✗ · 1 check running                ? help
              feat-a        feat-b        feat-c
feat-a        ✓ base        ✗ check       ✓
feat-b        ✗ check       ✓ base        ⚠ text
feat-c ↓      ✓             ⚠ text        ✓ base
── feat-a × feat-b · check failed 4s ago ───────────────────────────────────────
sh check.sh exited 127
bin/invoice.sh: 4: user_email: not found
feat-a changed: lib/user.sh, bin/welcome.sh · feat-b changed: bin/invoice.sh
── ←↑↓→/hjkl move · enter details · r recheck · L land row branch · q quit ──
```

Each cell is a pair of agents; the diagonal is each agent merged with base. `✓` clean, `✗` the check fails, `⚠` a text conflict, `⟳` checking, `⌛` stale (a recheck is queued), `·` not checked, `flaky?` passed only on a retry, and `↓` after a name means the branch is behind base. `NO_COLOR` is respected.

## Commands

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
crosscheck version
```

`watch --headless --once` snapshots every agent, runs every needed check to completion, writes the state file and exits, which suits scripts and CI. Exit codes: 0 ok, 1 failure, 2 usage error, 3 environment problem (for example git older than 2.38, or not inside a repository).

## Configuration

`crosscheck init` writes `.crosscheck.toml` at the repository root. Commit it.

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

| Key | Meaning |
|---|---|
| `base` | The branch agents land on. `init` takes it from `origin/HEAD`, else the main worktree's branch, else `main`. |
| `check` | The command that must pass on merged code. Keep it fast: about a minute or less. |
| `install`, `lockfiles` | Run `install` in a lane only when the content of a lockfile changes. |
| `keep` | Ignored paths that survive cleaning between checks, such as `node_modules` or `target`. |
| `lanes` | Checks that may run at once, 1 to 8. One lane avoids fights over ports and caches. |
| `debounce`, `poll` | How long a worktree must be quiet before a snapshot, and how often worktrees are polled. |
| `check_timeout` | A check running longer is stopped and reported as timed out. |
| `max_attribution_checks` | Check runs allowed after an all-in failure to find the failing pairs, 1 to 100. |
| `flaky_retry` | Re-run a failing check once; a pass on the retry is marked `flaky?`. |

`init` detects Go (`go.mod`), pnpm, npm, Cargo and Python projects, and falls back to `make test` with a warning.

## Agent integration

`crosscheck hooks print` prints everything below.

**Claude Code.** Add the PostToolUse hook to `.claude/settings.json`. After every tool call it delivers the agent's undelivered briefs as additional context, at most three, and then never again:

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

`crosscheck hooks print --block` adds a Stop hook that holds the end of a turn while the agent's branch fails a merge. It never blocks twice in a row. Register the MCP server too, so the agent can ask for status itself:

```bash
claude mcp add crosscheck -- crosscheck mcp
```

It offers `crosscheck_status` (the cells involving a worktree) and `crosscheck_brief` (the latest brief).

**Other agents** (Codex, Cursor, Gemini CLI and others): add the AGENTS.md paragraph from `hooks print`. It asks them to run `crosscheck status --json --worktree "$PWD"` before they finish.

Hooks always exit 0 and never write to stderr, so Crosscheck can't break an agent's session. Briefs state facts, are at most 2,000 characters, and have ANSI and control characters removed.

## FAQ

**How is this different from CI?** CI checks one branch after it's pushed, usually against main alone. Crosscheck checks your agents' work against each other's, uncommitted changes included, while it's still being written, on your machine. Keep your CI; Crosscheck tells you sooner.

**Does it change my agents' files?** No. It reads each worktree through a temporary index and never writes to a worktree, its index or its branch. Checks run in separate scratch worktrees under `.git/crosscheck/lanes/`. The only branch Crosscheck ever moves is base, and only when you land a branch (`crosscheck land`, or `L` in the dashboard) and its merge passes.

**Does my code leave my machine?** No. Crosscheck makes no network calls and no LLM calls, and its state stays in `.git/crosscheck/`.

**Which agents does it work with?** Any agent that works in its own git worktree. Claude Code gets briefs through a hook and can ask for status over MCP. Codex, Cursor, Gemini CLI and others read `crosscheck status --json`, which the AGENTS.md paragraph from `crosscheck hooks print` asks them to run.

## Limitations

- **Pairs, not triples.** Attribution assumes that if a set of branches passes, every subset passes too; delta debugging makes the same assumption, and it holds for typical build, type and test breakage. When it doesn't hold, Crosscheck can miss a failing pair, but it never reports a pair it didn't see fail. A failure that needs three or more branches keeps the all-in result red and marks the pairs it can't clear as "fails only when 3 or more branches are merged".
- **Text conflicts hide pairs.** An agent left out of the all-in merge because of a text conflict still gets its base cell checked, but its other pairs stay unknown until the conflict is resolved.
- **Fast checks only.** The design assumes a check that runs in about a minute or less. Slow suites work, but feedback slows with them.
- **Local and git only.** No Windows support, no remote or cloud agents, and no pull request integration in v1.
- **Uncommitted work is checked as is.** A half-finished edit can fail on its own; that shows on the diagonal and isn't sent to other agents as a brief.

## Security

Crosscheck runs exactly two commands from your repository: `check` and `install` from `.crosscheck.toml`. That's the same trust as running `make test` in a repository you cloned, so read the file in repositories you don't trust. It makes no network calls. Its state lives in `.git/crosscheck/` with mode 0700 and files 0600, because check output can contain secrets, and hooks never echo their input back.

To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Performance

Measured on an Intel i9-13900H laptop (Linux, Go 1.27.4, git 2.43). Ranges span several runs, some with other programs busy.

| Measure | Target | Measured |
|---|---|---|
| Snapshot, 5,000-file repo with a warm index | ≤ 300 ms | 22–68 ms |
| `merge-tree` per pair, 5,000-file repo | ≤ 150 ms | 2.6–10 ms |
| Last edit to a red pair cell, 2 agents, `lanes = 1` | ≤ debounce + 3 × check + 1 s | 1.45 s with a 1 s debounce (demo repo) |
| RSS with 8 agents | ≤ 100 MB | 17 MB (`VmRSS`) |
| Dashboard redraws | ≤ 10 per second | capped at 10; a state change is drawn within about 100 ms |
| `crosscheck demo`, start to red cell | ≤ 30 s | 11 s |

Right after a checkout, a worktree's index lists files written in the same second as the index itself, and git re-hashes those files to be safe. Until git next rewrites that index (a `git status`, `add` or `commit` in the worktree does it), each snapshot of a 5,000-file worktree takes 78–352 ms instead. The benchmarks are `BenchmarkSnapshot` and `BenchmarkSnapshotFreshCheckout` in `internal/gitx`.

## Roadmap

After v1.0.0:

- A speculative merge train that lands several finished branches in one round.
- Delta debugging for more than five agents.
- A second all-in run for agents left out because of text conflicts.
- overlayfs-backed lanes on Linux.
- A GitHub Action mode for cloud agents.
- Automatic installation of the hook configuration.
- A web dashboard, an fsnotify fast path, and a Homebrew tap.

## Contributing

Bug reports, ideas and pull requests are welcome. [Open an issue](https://github.com/nahoomg/crosscheck/issues/new/choose), or see [CONTRIBUTING.md](CONTRIBUTING.md) for setup and the checks every change passes. The design is in [docs/SPEC.md](docs/SPEC.md) and the decisions behind it in [docs/adr/](docs/adr/).

If Crosscheck is useful to you, a star helps other people find it.

## License

MIT. See [LICENSE](LICENSE).
