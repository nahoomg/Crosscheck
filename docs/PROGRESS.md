# Progress log

Append one entry per session, newest at the bottom. Keep each entry short and factual.

## Template

### YYYY-MM-DD — Phase N: title — session K
- **Done:** what was completed, with commit hashes.
- **Verification:** commands run, and whether they passed.
- **Decisions and why:** anything decided that isn't already in SPEC or an ADR.
- **Deviations from the spec:** what differs, and why.
- **Open issues:** bugs, risks or questions for the human.
- **Usage:** whether the session ended because of plan limits.
- **Exact next step:** the first thing the next session should do.

## Log

### 2026-11-30 — Phase 0: repo, scaffold, tooling, CI — session 1
- **Done:** decisions recorded on main (`04f9f55`); Go module `github.com/natnex/crosscheck` with `go 1.26.0`; `cmd/crosscheck` and `internal/cli` with `version`, usage text and exit codes (`639deed`); Makefile and `.golangci.yml` (`336acfe`); CI workflow (`42b72be`); README stub, CONTRIBUTING, CHANGELOG, LICENSE and `.editorconfig` (`50d0d1f`); ADR 0002 (`72f4c04`).
- **Verification:** `make check` exits 0 (vet, `0 issues.` from golangci-lint, `ok` for `internal/cli`). `./bin/crosscheck version` prints `crosscheck dev (commit none, built unknown)`. `./bin/crosscheck nope` prints usage and exits 2.
- **Prerequisites:** go1.27.4 linux/amd64 (installed for this build under `~/.local/go`, linked from `~/.local/bin`), git 2.43.0, GNU Make 4.3, jq-1.7, golangci-lint 2.15.0. `gh`, Docker and VHS aren't installed.
- **Decisions and why:** built locally first at the human's request (SPEC §11). Commits are authored as natnex. CLI writes go through one `fprintf` helper that ignores write errors, because golangci-lint's errcheck flags every unchecked `fmt.Fprintf` and the config must stay as written.
- **Deviations from the spec:** the Makefile uses a relative `TOOLS` path and a quoted `GOBIN` (SPEC §9.3, recorded in §11.1), because the checkout path contains a space.
- **Open issues:** GitHub tasks (repo, merge settings, PR, CI run, branch protection) are deferred until the human asks.
- **Usage:** not limited.
- **Exact next step:** Phase 1, `internal/gitx/run.go`.

### 2026-11-30 — Phase 1: gitx plumbing and snapshots — session 1
- **Done:** safe git runner, `Open` and the version check (`4afdd7d`); `internal/testutil` (`f141392`); worktree list and porcelain v2 status parsing, plus `Fingerprint` (`305d7e5`); `Snapshot` through a temporary index, and `CommitTree` (`1f36d0e`); `MergeTree`, `MergeBase`, `IsAncestor`, `RevParse` and `UpdateRefCAS` (`0698bcc`); benchmarks (`c4142f5`); `gitx.Agents`, the AC1.4 filter (`f6d709c`).
- **Verification:** `go test ./internal/gitx ./internal/testutil -race -count=1 -v`: all 21 tests pass. Benchmarks on a 5,000-file repo (i9-13900H, `-benchtime 5x` and `20x`): `BenchmarkSnapshot` 26–68 ms/op against the ≤ 300 ms target; `BenchmarkMergeTree` 2.6–2.9 ms/op against ≤ 150 ms.
- **Decisions and why:** status runs with `--branch`, so one process returns HEAD and the changed paths. The index copy keeps the source's modification time, so git's racy-entry checks behave as on the original. `commit-tree` always gets `--no-gpg-sign`, so a user's signing config can't change snapshot SHAs. Inherited `GIT_DIR`, `GIT_WORK_TREE`, `GIT_INDEX_FILE`, `GIT_COMMON_DIR` and `GIT_PREFIX` are dropped, so git always acts on the directory it's given. `RevParse` resolves to a commit (`<rev>^{commit}`).
- **Deviations from the spec:** `CommitTree` landed with snapshots, which need it, so commit 5's message names `rev-parse` instead of `commit-tree`. One extra commit adds `gitx.Agents` and `TestAC1_4_AgentsSkipLanesAndBase` for the filtering half of AC1.4; Phase 4's discovery uses it.
- **Open issues:** none.
- **Usage:** not limited.
- **Exact next step:** Phase 2, `internal/config`.

### 2026-11-30 — Phase 2: config, state store and demo steps — session 1
- **Done:** `internal/config` with `Load`, `Parse`, `Validate`, `Detect` and `Render` (`6122f7d`); `internal/state` with the SPEC §4.6 types, the atomic store, brief and error limits, delivered markers and `Sanitize` (`46b4fce`); `init`, `status` and `brief`, plus `gitx.DetectBase` and `testutil.Golden` (`91b9df4`); the scripted demo steps and the hidden `demo step` command (`e63a349`); ADR 0003 (`84ca910`).
- **Verification:** `go test ./internal/config ./internal/state ./internal/cli ./internal/demo -race -count=1`: `ok` for all four. `demo step setup` then `sh check.sh` prints `all scripts ran`. `init` in a temp repo with `go.mod` prints `wrote .crosscheck.toml (detected: go)`.
- **Decisions and why:** unknown keys in `.crosscheck.toml` are errors (exit 2), so a typo such as `lane = 2` isn't silently ignored. Validation reports every problem at once. The state file is indented JSON with empty lists written as `[]`. `status --worktree` lists that agent's cells instead of a half-empty matrix. `brief` without a brief exits 1 in text mode; `--json` always exits 0 with `found`. The `-update` flag lives in `testutil`, and every test package links it, so `go test ./... -update` works everywhere. The demo repo also sets `commit.gpgSign=false` and an empty `core.hooksPath`, so a developer's global signing or hooks can't break it.
- **Deviations from the spec:** `gitx.DetectBase` (a small gitx addition) landed in Phase 2, because `init` needs base detection. AC "invalid duration exits 2" is proved by `TestConfigErrorExits2` (the CLI's error mapping); the first command that loads the config is `watch` in Phase 4.
- **Open issues:** none.
- **Usage:** not limited.
- **Exact next step:** Phase 3, `internal/lane`.

### 2026-11-30 — Phase 3: lanes and process runner — session 1
- **Done:** the module moved to `github.com/nahoomg/crosscheck` (`c9a8a2f`, merged on its own branch). Lane worktrees with `flock` locks, plus gitx worktree helpers (`9d6f36a`); the process-group runner with timeouts, cancellation and a 64 KiB output tail (`71ae8ef`); lane preparation with keep paths, lockfile-gated installs and `Manager.Run` (`82bd8c2`); ADR 0004 (`3386144`).
- **Verification:** `go test ./internal/lane -race -count=1 -v`: all 14 tests pass. `TestAC3_2` logs the group gone 6 ms after cancel, and 2.008 s when the children ignore SIGTERM, both under 3 s.
- **Decisions and why:** the human confirmed their GitHub login is `nahoomg` after an empty clone of `github.com/nahoomg/Crosscheck` appeared in the project folder. That folder is untouched and listed in `.git/info/exclude`. Commits stay authored as natnex. Lanes are created with `--no-checkout`, because preparing them checks out the commit anyway. The land lane is created on first use under its own lock instead of at startup, so `land` and `watch` never race to create it. Lockfiles are compared by blob ID (`git rev-parse <commit>:<path>`), which changes exactly when their content does and avoids reading the files. A timeout of zero means no deadline. Checks run without inherited `GIT_DIR`-style variables. Anything a check leaves running in its group is killed when it ends.
- **Deviations from the spec:** the runner commit came before the preparation commit, because installs need the runner. Planned commits 2 and 3 swapped places.
- **Open issues:** none.
- **Usage:** not limited.
- **Exact next step:** Phase 4, engine watchers in `internal/engine`.

### 2026-11-30 — Phase 4: engine core — session 1
- **Done:** watchers with quiet detection (`2423886`); the scheduler with discovery, generations and `--once` snapshot retries (`964b7dd`); pair, base and all-in merges with cached git results (`466253c`); the prioritized job queue, cancellation, `Run`, `Tick` and subscriptions (`e70ac26`); loading the previous state (`c2f281a`); `watch --headless [--once]`, the watch lock and the status warning (`fa67383`); a fix so a cancelled run never plans or writes (`53f9ee3`).
- **Verification:** `go test ./internal/engine -race -count=1 -v`: all 21 tests pass. SPEC §12.3 setup and steps 1–2 on the built binary: step 1 shows every cell ✓, step 2 prints `?? bin/invoice.sh`, then `status --json | jq -r .all_in.result` prints `fail`.
- **Decisions and why:** check results are memoized by merged tree, because a check sees only files: the same tree gives the same result, whichever commits produced it. A job is cancelled when its tree is no longer wanted after re-planning. That covers both SPEC §6.5 triggers (a member's new generation, and base moving) and keeps a job whose tree didn't change. A generation bumps only when the snapshot SHA changes. Watchers take snapshots themselves and send the result, so the scheduler never blocks on git. Their interface is `Fingerprinter` with `Fingerprint` and `Snapshot`. A check that couldn't run (as opposed to failing) is retried after 30 s. The state file is rewritten only when something besides its timestamp changes, and cells keep the time of their last change, also across `--once` runs. Engine logs go to `crosscheck.log`; `watch --headless` prints one line per change. `watch` without `--headless` exits 2 until the TUI lands in Phase 7.
- **Deviations from the spec:** `TestCancelOnGenerationBump` runs in real time with deadlines instead of a synctest bubble, because it runs real git and synctest advises against external processes. The watcher tests use synctest as planned. A previous state with another version is ignored and overwritten, rather than stopping the engine.
- **Open issues:** none.
- **Usage:** not limited.
- **Exact next step:** Phase 5, attribution in `internal/engine`.

### 2026-11-30 — Phase 5: attribution and briefs — session 1
- **Done:** attribution of all-in failures within the budget (`aa7a1a0`); the flaky retry (`f709ad5`); briefs on cell transitions, with sanitizing, the 2,000-character cap and seq continuing from the loaded state (`51689eb`).
- **Verification:** `go test ./internal/engine -race -count=1 -run 'AC3|AC4|Brief' -v`: all 10 tests pass, including the seven `TestAC3_6` cases. SPEC §12.3 steps 1–3 on the built binary: step 3 prints exactly one failing cell, feat-a × feat-b, whose output contains `user_email`, and `status --json | jq '.briefs | length'` prints `2`.
- **Decisions and why:** SPEC §6.6 step 7 contradicts step 6, which marks every checked pair. So when no pair fails and the budget lasted, pairs that passed only their own pair check become `unknown` with "fails only when 3 or more branches are merged". Pairs cleared by a passing leave-one-out set stay `clean`, because a passing superset clears them. The budget counts every check run that finishes after the all-in failure: base checks, retries and attribution checks. With the default budget of 10 and at most 8 agents, base checks alone never exceed it. A pair check checks base merged with the two snapshots, so it shares memoized results with leave-one-out sets of the same members. Pairs with a member whose base cell fails are `unknown` ("not attributed: X fails against main on its own") and produce no briefs. A base cell that becomes a text conflict because base moved gets a brief too, worded like the base-move brief. Briefs list at most 10 changed files and 3 commit subjects.
- **Deviations from the spec:** none beyond the step 7 reading above.
- **Open issues:** none.
- **Usage:** not limited.
- **Exact next step:** Phase 6, `internal/hook`.

### 2026-11-30 — Phase 6: agent feedback, hooks and MCP — session 1
- **Done:** the PostToolUse hook (`7877ed6`); the optional blocking Stop hook with the `stop_hook_active` guard (`6b1cccc`); `hooks print [--block]` (`d45bc5f`); the MCP server with `crosscheck_status` and `crosscheck_brief` on go-sdk v1.7.0 (`5e2bded`).
- **Verification:** `go test ./internal/hook ./internal/mcpserver -race -count=1 -v`: all 9 tests pass. SPEC §12.3 steps 1–4 on the built binary: step 4 prints the brief, word for word as in SPEC §4.3, and the second identical call prints nothing. `crosscheck mcp` driven over real stdio returns feat-b's two cells and exits 0 when the client closes.
- **Decisions and why:** a hook never creates the state directory, and logs only when it already exists. A panic inside a hook is swallowed, so a bug can't break a session. Unknown hook names and bad flags exit 0 silently. Hook JSON is written without HTML escaping, so `<`, `>` and `&` read naturally. With `--block`, `hooks print` emits one settings snippet holding both hooks, so it can be pasted at once. MCP tools find the repository from the worktree they're given (the nearest existing directory), else from the server's directory; the server starts outside a repository and its tools explain the problem. go-sdk v1.7.0 needs Go 1.25, so `go.mod` stays at 1.26.
- **Deviations from the spec:** none.
- **Open issues:** none.
- **Usage:** not limited.
- **Exact next step:** Phase 7, the TUI (`internal/tui`), after reading Bubble Tea v2's `UPGRADE_GUIDE_V2.md`.

### 2026-11-30 — Phase 7: TUI dashboard — session 1
- **Done:** `Engine.Recheck` (`36b0dd0`); the pure `render` with matrix, detail panel, help, errors and narration (`dd22bd4`); the Bubble Tea v2 model with keys, the state subscription and a 1 s clock (`5ece676`); new subscribers receive the latest state at once (`581fe01`); `watch` starts the TUI and logs to `crosscheck.log` (`e8e6988`).
- **Verification:** `go test ./internal/tui ./internal/engine -race -count=1 -v`: all tests pass; `TestRerenderOnStateUpdate` logs a redraw about 100 ms after a state update (AC5.2: 200 ms). Manual check, run with `script` because no human terminal was attached: `crosscheck watch` drew the dashboard in a 100×30 pseudo-terminal, the feat-a × feat-b cell turned red 1.45 s after `rename` and `use-old`, and SIGTERM exited 0.
- **Decisions and why:** read `UPGRADE_GUIDE_V2.md` first, as CLAUDE.md asks; Bubble Tea v2.1.3 and Lip Gloss v2.1.1. Redraws are capped with `tea.WithFPS(10)` (SPEC §7). The selection is shown in reverse video, which NO_COLOR allows; NO_COLOR removes colours only. The detail panel is open by default. Each side's changed files come from its base cell. "N checks running" is estimated from the cells (all-in, base cells being checked, attribution), because the state file doesn't count jobs. `Subscribe` now replays the latest state, so the dashboard never waits for the next change to draw. The `L` key and its footer entry arrive with landing in Phase 8.
- **Deviations from the spec:** one extra commit, `feat(engine): give new subscribers the latest state`. `TestRecheckResnapshots` tells checked commits apart by content, because watchers report in any order.
- **Open issues:** none.
- **Usage:** not limited.
- **Exact next step:** Phase 8, `Engine.Land`.

### 2026-11-30 — Phase 8: land — session 1
- **Done:** `Engine.Land` with the land lock, target resolution, dirty refusals, notes, the checked merge, the compare-and-swap or fast-forward, one retry and `--dry-run`, plus gitx `MergeCommit` and `FastForward` (`32dbed3`); `crosscheck land` (`a59627d`); the TUI's `L` key with confirmation (`c142f54`); ADR 0005 (`68dc251`); the changelog (`b993fa9`).
- **Verification:** `go test ./internal/engine -race -count=1 -run 'AC5|Land' -v`: all 12 tests pass. SPEC §12.3 steps 1–8 on the built binary all match their expected output: one failing cell at step 3, the brief once at step 4, the note then `landed feat-a into main at 83ede8b` at step 5, feat-b's id and the "main moved" brief at step 6, every cell ✓ at step 7, and `landed feat-b into main at 73c371d` then `all scripts ran` at step 8.
- **Decisions and why:** the merge is built with `merge-tree` and `commit-tree` (the user's identity, the SPEC's message), and the land lane checks it out through `lane.Runner`. SPEC §6.8 runs `git merge` inside the lane; the commit is the same, and `Runner` stays landing's only lane dependency (ADR 0005). A dirty base worktree is refused before the check and again before moving. A branch already in base reports "already in main" and exits 0. A target that is the base branch, or a detached worktree, is refused. Land waits for `land.lock` rather than failing. The TUI receives landing through an adapter that returns one line, so `internal/tui` still imports only `state`.
- **Deviations from the spec:** the merge mechanism above.
- **Open issues:** none.
- **Usage:** not limited.
- **Exact next step:** Phase 9, `crosscheck demo`.

### 2026-11-30 — Phase 9: demo command and end-to-end test — session 1
- **Done:** `crosscheck demo [--keep] [--headless]` with the SPEC §4.7 director, plus the dashboard's narration line and cell selection (`484240d`); `internal/e2e` (`1804fd8`); `demo/crosscheck.tape` (`f61d0d4`).
- **Verification:** `make e2e`: `--- PASS: TestE2EMainFlow`, all eight SPEC §12.3 steps against a freshly built binary. `./bin/crosscheck demo --headless`: the nine narration lines in order, ending with `Demo finished.`, exit 0 after 26 s. `TestAC5_8_DemoHeadlessFinishes`: the red cell after 11 s (limit 30 s), finished after 25 s, temp repository removed. The dashboard tour also ran to "Demo finished." in a 100×30 pseudo-terminal; `q` exited 0.
- **Decisions and why:** the director waits for the first all-in pass before the "+3 s" rename, so the dashboard starts green and the change is visible; the red cell still comes about 11 s in. The director drives the UI through an interface (`Narrate`, `Select`): `tui.Dashboard` implements it, and so does `demo.Lines` for `--headless`. The CLI's engine adapter serves both the TUI and the demo, so neither imports the engine. A stuck step quits the dashboard and exits 1, naming the step. `TestAC5_8` is skipped with `-short`, because the tour takes about 25 s.
- **Deviations from the spec:** none.
- **Open issues:** the README GIF isn't recorded. VHS, ttyd and ffmpeg aren't installed, and installing them needs the human's approval. To record it: install VHS, then run `make build && vhs demo/crosscheck.tape && cp demo/out/crosscheck.gif docs/crosscheck.gif`.
- **Usage:** not limited.
- **Exact next step:** Phase 10, hardening with `go test -race -count=5 ./...`.

### 2026-11-30 — Phase 10: hardening, README, release v1.0.0 — session 1 (in progress)
- **Done:** the v1 README; launch drafts in `docs/launch/`; `.goreleaser.yaml` and `.github/workflows/release.yml`, copied verbatim from SPEC §9.5. Import boundaries checked with `go list -deps`: every package matches CLAUDE.md, and only `internal/gitx` runs git.
- **Verification so far:** SPEC §12.3 steps 1–8 pass on the built binary (Phase 8), `make e2e` passes, and `TestAC5_8` finishes in 25 s.
- **Usage:** the session stopped at the plan's usage limit.
- **Exact next step:**
  1. Run `go test -race -count=5 ./...`; a run had started when the session stopped. Fix any flaky test as its own `fix:` commit with a regression test.
  2. Measure RSS with 8 agents (`watch --headless`, read VmRSS), and put the number in the README's performance table, which currently points here.
  3. Run `goreleaser check` and `goreleaser release --snapshot --clean`. GoReleaser isn't installed; installing it needs the human's approval. Until then, cross-compile the four targets with `CGO_ENABLED=0`.
  4. Record the README GIF (needs VHS, ttyd and ffmpeg) and run the clean-machine test (needs Docker).
  5. Tick PLAN, merge `phase-10-release` into main, and rename CHANGELOG's `Unreleased` when v1.0.0 is tagged. Tagging and the GitHub release need the GitHub repository, which is deferred until the human asks (SPEC §11).

### 2026-11-30 — Phase 10: hardening, README, release v1.0.0 — session 2
- **Done:** completed Phase 10 local hardening, SPEC §12.3 manual walkthrough, benchmark re-run, 8-agent RSS measurement, and four-target `CGO_ENABLED=0` cross-compilation (`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`). Updated `README.md` with the measured 8-agent RSS (`17 MB`, peak `17,256 kB` `VmHWM`/`VmRSS`) and `merge-tree` range (`2.6–4.8 ms`). Updated `docs/PLAN.md`.
- **Verification:**
  - `go test -race -count=5 ./...`: all 12 tested packages passed (`cmd/crosscheck` has `[no test files]`), zero flaky tests.
  - SPEC §12.3 steps 1–8 against `./bin/crosscheck`: all 8 steps matched expected output (`landed feat-a`, `landed feat-b`, `all scripts ran`).
  - `go test ./internal/gitx -run '^$' -bench . -benchtime 20x -count=3`: `BenchmarkMergeTree` `4.30–4.50 ms/op` (`4.22–4.83 ms/op` across 5x/20x); `BenchmarkSnapshot` `137.7–338.7 ms/op` (`352.0 ms/op` at 50x) when `git worktree add` finishes within the same second as the checkout (exercising racy-git stat checks in `git status`/`git add -A`), vs ~17 ms for `git status` + `git add` on a warm index past the checkout second (`26–68 ms/op` total in Phase 1).
  - 8-agent `watch --headless`: `17,084 kB` `VmRSS`/`VmHWM` on base+single failure, `17,256 kB` `VmRSS`/`VmHWM` under all-in failure + attribution checks (target ≤ 100 MB).
  - Cross-compiled all four targets with `CGO_ENABLED=0` and `.goreleaser.yaml` `ldflags`; `crosscheck_linux_amd64 version` printed `crosscheck 1.0.0`.
- **Decisions and why:** kept `CHANGELOG.md` as `Unreleased` and kept `phase-10-release` unmerged until external-tool items and the GitHub release (SPEC §11) are approved by the human.
- **Deviations from the spec:** none.
- **Open issues:** GoReleaser (`goreleaser`), VHS/ttyd/ffmpeg (`docs/crosscheck.gif`), Docker (clean-machine test), and `gh` / GitHub remote are not installed/configured in this environment.
- **Usage:** not limited.
- **Exact next step:**
  1. Install GoReleaser with human approval (`go install github.com/goreleaser/goreleaser/v2@latest`), then run `goreleaser check` and `goreleaser release --snapshot --clean`.
  2. Record `docs/crosscheck.gif` (`make build && vhs demo/crosscheck.tape && cp demo/out/crosscheck.gif docs/crosscheck.gif`) and run the Docker `ubuntu:24.04` clean-machine test.
  3. When ready to publish: rename `CHANGELOG.md`'s `Unreleased` to `1.0.0`, merge `phase-10-release` into `main`, create/push the GitHub repo and branch protection, tag `v1.0.0`, and push the tag.

### 2026-11-30 — Phase 10: hardening, README, release v1.0.0 — session 3
- **Done:** installed GoReleaser `v2.20.3` into `bin/tools/goreleaser`, ran `goreleaser release --snapshot --clean` (produced all four archives and `checksums.txt` in `dist/`), verified `sha256sum -c checksums.txt`, and ran `crosscheck demo --headless` from the extracted `crosscheck_linux_amd64.tar.gz` binary in a clean `env -i` environment.
- **Verification:**
  - `./bin/tools/goreleaser check`: failed only with `scm releases: no remote configured to list refs from` (expected while the repo is local-only without an `origin` remote; no deprecated config keys flagged).
  - `./bin/tools/goreleaser release --snapshot --clean`: succeeded in 2 s; created `crosscheck_linux_amd64.tar.gz`, `crosscheck_linux_arm64.tar.gz`, `crosscheck_darwin_amd64.tar.gz`, `crosscheck_darwin_arm64.tar.gz`, and `checksums.txt` in `dist/`.
  - `(cd dist && sha256sum -c checksums.txt)`: all 4 archives `OK`.
  - Extracted `crosscheck_linux_amd64.tar.gz` in minimal `env -i` (`HOME`, `PATH` only): `crosscheck demo --headless` completed the full tour cleanly in `25.38 s`.
- **Decisions and why:** kept `.goreleaser.yaml` verbatim per SPEC §9.5 rather than hardcoding a `release.github` block solely for local-only `goreleaser check`. Kept `dist/` untracked via `.gitignore`.
- **Deviations from the spec:** none.
- **Open issues:**
  - `docs/crosscheck.gif` recording is blocked locally (`vhs`, `ttyd`, `ffmpeg`, and Chromium are not installed).
  - `ubuntu:24.04` Docker container clean-machine test is blocked locally (`docker` is not installed).
  - `CHANGELOG.md` `1.0.0` release header, merge to `main`, GitHub repo creation (`gh` not installed), branch protection, and `v1.0.0` tag wait on publishing approval (SPEC §11).
- **Usage:** not limited.
- **Exact next step:** install/run `vhs` + `ttyd` + `ffmpeg` (for `docs/crosscheck.gif`) and `docker` (for the `ubuntu:24.04` clean-machine test) on a machine with those tools (or approve installing them), then once `origin` exists: run `goreleaser check`, rename `CHANGELOG.md`'s `Unreleased` to `1.0.0`, merge `phase-10-release` into `main`, and tag/push `v1.0.0`.

### 2026-11-30 — Phase 10: hardening, README, release v1.0.0 — session 4
- **Done:** installed `vhs` `v0.12.1`, `ttyd` `1.7.7`, `ffmpeg`, and `gh` `2.106.0` into `bin/tools/` (plus `go-rod` Chromium in `~/.cache/rod/`), recorded `demo/out/crosscheck.gif` from `demo/crosscheck.tape`, verified extracted frames, and copied it to `docs/crosscheck.gif` (`333K`). Ticked README in `docs/PLAN.md`.
- **Verification:**
  - `./bin/tools/vhs demo/crosscheck.tape` exited 0 and generated `demo/out/crosscheck.gif` (`333K`, `1200x700`); extracted frames via `ffmpeg` confirmed the green start, red `feat-b × feat-a` cell + brief, and `Demo finished.` ending.
  - `./bin/tools/gh auth status`: `You are not logged into any GitHub hosts. To log in, run: gh auth login`.
  - `sudo -n true`: exited 1 with `sudo: a password is required` (cannot install `docker.io` non-interactively).
- **Decisions and why:** kept `CHANGELOG.md` as `Unreleased`, left `phase-10-release` unmerged, and did not create a GitHub repo because `docker.io` requires interactive `sudo` and `gh` is not authenticated yet.
- **Deviations from the spec:** none.
- **Open issues:**
  - `ubuntu:24.04` Docker container clean-machine test requires the human to install/run Docker (`sudo apt install -y docker.io`).
  - GitHub publishing requires `gh auth login`, confirming `nahoomg/crosscheck` vs existing `nahoomg/Crosscheck`, running `goreleaser check` with `origin`, renaming `CHANGELOG.md`'s `Unreleased` to `1.0.0`, merging `phase-10-release` into `main`, and tagging/pushing `v1.0.0`.
- **Usage:** not limited.
- **Exact next step:**
  1. Run the Docker clean-machine test after installing Docker (`sudo apt install -y docker.io`).
  2. Authenticate `./bin/tools/gh auth login`, then create/push the `nahoomg/crosscheck` repo, run `./bin/tools/goreleaser check`, rename `CHANGELOG.md`'s `Unreleased` to `1.0.0`, merge `phase-10-release` into `main`, and tag/push `v1.0.0`.

### 2026-11-30 — Phase 10: hardening, README, release v1.0.0 — session 5
- **Done:** fixed `BenchmarkSnapshot`, which measured a fresh checkout instead of a warm index: it wrote the index in the same second as all 5,000 files, so git re-hashed every racily clean entry. It now settles the index first, and `BenchmarkSnapshotFreshCheckout` keeps the old case (`81c530c`). The README now gives both timings (`6c5fa97`). Phase 10's local work is merged into main.
- **Verification:** `go test ./internal/gitx -run '^$' -bench . -benchtime 20x -count 4` (CPU governor `powersave`): `BenchmarkSnapshot` 22–51 ms/op, `BenchmarkSnapshotFreshCheckout` 78–90 ms/op (up to 352 ms/op in session 2), `BenchmarkMergeTree` 3.7–5.9 ms/op. `make check` exits 0.
- **Decisions and why:** `gitx.Snapshot` keeps preserving the index's modification time; dropping it would make racily clean entries look clean and risk stale snapshot content. The fresh-checkout cost lasts only until git next rewrites the agent's index, so it's documented rather than worked around.
- **Deviations from the spec:** none.
- **Open issues:** the same two blockers, rechecked this session.
  - Docker: `docker info` is refused (`natnex` isn't in the `docker` group, and `sudo` needs a password).
  - GitHub: `bin/tools/gh` isn't signed in. The public repo `github.com/nahoomg/Crosscheck` exists and is empty (created 2026-11-30); GitHub resolves the lowercase module path to it.
- **Usage:** not limited.
- **Exact next step:**
  1. The human runs the clean-machine test: `sudo docker run --rm -v "$PWD/dist:/dist:ro" ubuntu:24.04 bash -lc 'apt-get update && apt-get install -y --no-install-recommends git ca-certificates && mkdir -p ~/.local/bin && tar -xzf /dist/crosscheck_linux_amd64.tar.gz -C ~/.local/bin crosscheck && time ~/.local/bin/crosscheck demo --headless'`.
  2. The human runs `./bin/tools/gh auth login` and approves publishing. Then: add `origin`, push main, run `bin/tools/goreleaser check`, set merge-commit-only and branch protection, rename CHANGELOG's `Unreleased` to `1.0.0`, tag `v1.0.0` and push the tag.

### 2026-11-30 — Phase 10: clean-machine test — session 5, continued
- **Done:** the human ran the clean-machine test with `sudo docker run --rm -v "$PWD/dist:/dist:ro" ubuntu:24.04 bash -lc '…'`: install `git` and `ca-certificates`, extract `dist/crosscheck_linux_amd64.tar.gz` into `~/.local/bin`, then `time ~/.local/bin/crosscheck demo --headless`.
- **Verification:** inside the container, the demo printed all nine narration lines in order, from "Two agents are working…" to "Demo finished.", in `real 0m25.109s`. Earlier runs show the red cell about 11 s in. The package downloads before it took about a minute on this connection (34.3 MB of package lists in 18 s, then 16.2 MB of packages). The whole procedure, from `docker run` to the red cell, wasn't timed as one span.
- **Decisions and why:** the PLAN item is ticked. Phase 10's acceptance criterion (red cell under 2 minutes after the first command) is met by these numbers: about 1 minute of installs plus about 11 s.
- **Deviations from the spec:** none.
- **Open issues:** GitHub publishing (sign-in to `gh`, then the human's approval).
- **Usage:** not limited.
- **Exact next step:** the human runs `./bin/tools/gh auth login` and approves publishing to `github.com/nahoomg/Crosscheck`. Then push main, run `bin/tools/goreleaser check`, set merge-commit-only and branch protection, rename CHANGELOG's `Unreleased` to `1.0.0`, tag `v1.0.0` and push the tag.

### 2026-11-30 — Phase 10: publishing — session 5, continued
- **Done:** the human signed in to `gh` as `nahoomg` and approved publishing to the empty public repo `github.com/nahoomg/Crosscheck`. A secret scan of all history was clean. Main, including the 1.0.0 changelog entry (`ba5e737`), was pushed: the one push to main CLAUDE.md allows. The repository now allows merge commits only and deletes branches on merge. `bin/tools/goreleaser check` passes now that `origin` exists.
- **Verification:** the first CI run (`46493526831`) failed in `test (1.26.x)`: `TestSnapshotIsDeterministic` compared `%aI` output, which the runner's newer git prints as `2000-01-01T00:00:00Z` and git 2.43 as `+00:00`. Lint passed, every other package passed, and the 1.27.x job was cancelled with it. Fixed by comparing `%at`/`%ct` (`946684800`) in `test(gitx): compare snapshot dates as Unix timestamps`; `make check` exits 0.
- **Decisions and why:** the fix goes through this phase's PR, because main takes no direct pushes after the first. GitHub resolves the lowercase module path `github.com/nahoomg/crosscheck` to the repo, so the repo keeps its capitalized name.
- **Deviations from the spec:** the repo existed already, so `gh repo create --push` became `git remote add origin` plus the initial push. The changelog is dated 2026-11-30, not 2026-12-08.
- **Open issues:** none.
- **Usage:** not limited.
- **Exact next step:** once CI passes on this PR, protect main (`required_status_checks: ci`). After the human merges the PR, tag `v1.0.0` on main, push the tag, and confirm the release has four archives and `checksums.txt`.

### 2026-12-01 — Phase 10: release v1.0.0 — session 5, continued
- **Done:** at the human's request, merged PR #1 with a merge commit (`7b689f2`), tagged it `v1.0.0` and pushed the tag. The release workflow published https://github.com/nahoomg/Crosscheck/releases/tag/v1.0.0.
- **Verification:**
  - Release run `46611554179`: success. CI on `7b689f2`: success.
  - `gh release view v1.0.0`: `crosscheck_linux_amd64.tar.gz` (3,617,347 B), `crosscheck_linux_arm64.tar.gz` (3,279,005 B), `crosscheck_darwin_amd64.tar.gz` (3,671,800 B), `crosscheck_darwin_arm64.tar.gz` (3,397,708 B) and `checksums.txt`. Not a draft, not a prerelease.
  - The README one-liner, run verbatim with its lowercase URL in a throwaway `HOME`, installed a binary that prints `crosscheck 1.0.0 (commit 7b689f2, built 2026-12-01T08:56:22Z)`.
  - The archive matches `checksums.txt`.
  - `env -i HOME=… PATH=… crosscheck demo --headless` finished the tour, exit 0, in 25.2 s.
  - `go list -m github.com/nahoomg/crosscheck@latest` through proxy.golang.org resolves `v1.0.0`, so `go install …@latest` works.
- **Decisions and why:** the clean-machine repeat with the real one-liner ran in a clean `env -i` environment instead of Docker, because Docker needs the human's `sudo`. The Docker run with the local archive passed on 2026-11-30.
- **Deviations from the spec:** none beyond those already recorded.
- **Open issues:** none. Every phase of PLAN is done; SPEC §3.2's stretch goals come after v1.0.0.
- **Usage:** not limited.
- **Exact next step:** none for v1.0.0. Future work starts from SPEC §3.2.
