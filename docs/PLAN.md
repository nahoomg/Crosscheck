# Crosscheck: phase plan

Each phase fits in one fresh Claude Code session. Run `/ship-phase <N>`.

**Order:** 0 → 1 → (2 ∥ 3) → 4 → 5 → (6 ∥ 7) → 8 → 9 → 10.
- Phases marked ∥ touch different packages, so they can run in separate worktrees at the same time.
- On the Pro plan, run them one after another.

**Time box (2026):**

| Day | Phases |
|---|---|
| Tue Dec 1 | 0, 1 |
| Wed Dec 2 | 2, 3 |
| Thu Dec 3 | 4 |
| Fri Dec 4 | 5 |
| Sat Dec 5 | 6, 7 |
| Sun Dec 6 | 8 |
| Mon Dec 7 | 9, then feature freeze |
| Tue Dec 8 | 10 |
| Wed Dec 9 | Buffer and launch |

The cut line is in SPEC §3.4.

**Every phase ends the same way:**
1. `make check` passes.
2. The phase's verification commands have run, and their output is in the PR.
3. The reviewer subagent finds no correctness gaps.
4. A PR is open. While the repo is local-only (SPEC §11), the phase branch is merged into local main with `git merge --no-ff` instead.
5. PLAN and PROGRESS are updated.

Each `feat` commit includes the tests for what it adds.

---

## Phase 0: repo, scaffold, tooling, CI
**Goal:** a public GitHub repo whose Go module builds, lints and tests green in CI, with main protected and merge commits enforced.

**Tasks**
- [x] Record the SPEC §11 decisions on main as `docs: resolve open decisions` (first-session prompt), before creating the repo.
- [x] Check prerequisites and record the versions in PROGRESS:
  - `go version` (1.27.x)
  - `git --version` (2.38 or later)
  - `gh auth status`
  - `jq --version`
  - `make --version`
- [x] Create the GitHub repo and push main, using the confirmed name: `gh repo create crosscheck --public --source . --remote origin --push`. *(The human created the empty public repo `nahoomg/Crosscheck`; main was pushed to it on 2026-11-30.)*
- [x] Allow merge commits only: `gh repo edit --enable-merge-commit --enable-squash-merge=false --enable-rebase-merge=false --delete-branch-on-merge`. *(Done 2026-11-30.)*
- [x] `git switch -c phase-0-scaffold`
- [x] `go mod init github.com/nahoomg/crosscheck`, then `go mod edit -go=1.26.0`.
- [x] `cmd/crosscheck/main.go`:
  - `var version, commit, date = "dev", "none", "unknown"`;
  - `ctx` from `signal.NotifyContext` (SIGINT, SIGTERM);
  - `os.Exit(cli.Run(ctx, os.Args[1:], cli.IO{In: os.Stdin, Out: os.Stdout, Err: os.Stderr}, cli.BuildInfo{Version: version, Commit: commit, Date: date}))`.
- [x] `internal/cli`: `Run` as in SPEC §5.2, a `version` subcommand, usage text, and exit 2 for unknown commands.
- [x] Add these exactly as written in the SPEC: `Makefile` (§9.3), `.golangci.yml` (§9.2) and `.github/workflows/ci.yml` (§9.4).
- [x] Docs and repo files:
  - LICENSE: MIT, 2026, nahoomg
  - README stub: a one-sentence pitch and status "in development"
  - CONTRIBUTING.md
  - CHANGELOG.md: Keep a Changelog, with an `Unreleased` section
  - `.editorconfig`
- [x] `docs/adr/0002-use-stdlib-flag-for-the-cli.md` from the template.
- [x] Push, open the PR, and wait for CI to pass. *(PR #1, 2026-11-30: CI green on Go 1.26.x and 1.27.x.)*
- [x] Protect main. CI must have passed once first, so GitHub knows the `ci` check. *(Done 2026-11-30: `ci` required and up to date, admins included, no force pushes or deletions.)*
  ```bash
  gh api -X PUT "repos/{owner}/{repo}/branches/main/protection" --input - <<'EOF'
  {"required_status_checks":{"strict":true,"contexts":["ci"]},"enforce_admins":true,"required_pull_request_reviews":null,"restrictions":null,"allow_force_pushes":false,"allow_deletions":false}
  EOF
  ```

**Acceptance criteria**
- `make check` exits 0 locally.
- CI is green on the PR, including the `ci` job. *(Met on PR #1.)*
- `./bin/crosscheck version` prints `crosscheck dev (commit none, built unknown)`.
- An unknown subcommand prints usage to stderr and exits 2.
- main requires the `ci` check, and the repo allows merge commits only. *(Met 2026-11-30.)*

**Tests to add:** `TestVersionOutput` and `TestUnknownCommandExits2` in `internal/cli/cli_test.go`.

**Verification (expected output)**
- `make check`: exits 0. Every package shows `ok` or `[no test files]`, with no `FAIL`.
- `make build && ./bin/crosscheck version`: `crosscheck dev (commit none, built unknown)`.
- `./bin/crosscheck nope; echo "exit=$?"`: usage text, then `exit=2`.
- `gh pr checks --watch`: every check passes.
- `gh api "repos/{owner}/{repo}/branches/main/protection" --jq .required_status_checks.contexts`: `["ci"]`.

**Planned commits**
1. `feat(cli): add version command, usage and exit codes`
2. `build: add Makefile and golangci-lint v2 configuration`
3. `ci: add GitHub Actions workflow with aggregate ci job`
4. `docs: add README, CONTRIBUTING, CHANGELOG and LICENSE`
5. `docs(adr): record the stdlib flag decision`

**Files:** `go.mod`, `cmd/crosscheck/main.go`, `internal/cli/*`, `Makefile`, `.golangci.yml`, `.github/workflows/ci.yml`, `README.md`, `CONTRIBUTING.md`, `CHANGELOG.md`, `LICENSE`, `.editorconfig`, `docs/adr/0002-use-stdlib-flag-for-the-cli.md`

---

## Phase 1: gitx plumbing and snapshots
**Goal:** every git operation Crosscheck needs, tested against real repos. Timings are measured now, because snapshot and merge speed are the main technical risk.

**Tasks**
- [x] `internal/gitx/run.go`: one helper that runs git with `GIT_OPTIONAL_LOCKS=0`, `LC_ALL=C` and `GIT_TERMINAL_PROMPT=0`. It returns stdout, or an error carrying the subcommand and trimmed stderr. Export it as `Command`.
- [x] `Open`:
  - parse `git version`, and return `ErrGitTooOld` below 2.38;
  - find the common dir with `git rev-parse --git-common-dir`, made absolute.
- [x] `internal/testutil`, built on `gitx.Command`:
  - `NewRepo(t)`
  - `AddWorktree(t, repo, branch)`
  - `WriteFile`
  - `Commit`
  - the git environment from SPEC §9.1
- [x] `Worktrees`, parsing `git worktree list --porcelain -z`.
- [x] `Status`, parsing `git status --porcelain=v2 -z --untracked-files=all`.
- [x] `Fingerprint` (SPEC §6.2).
- [x] `Snapshot` (SPEC §6.3), including the index-copy fast path and its fallback.
- [x] Wrappers for `MergeTree`, `CommitTree`, `MergeBase` and `RevParse`.
- [x] `UpdateRefCAS`: runs `git update-ref <ref> <new> <old>`, and maps git's "but expected" error to `ErrRefMoved`.
- [x] Benchmarks `BenchmarkSnapshot` and `BenchmarkMergeTree` on a generated 5,000-file repo:
  - record the results in PROGRESS against SPEC §7;
  - if either misses its target by more than 2×, tell the human before Phase 2.

**Acceptance criteria:** AC1.1, AC1.5, and the filtering half of AC1.4 (lanes and the base worktree are recognised by path and branch).

**Tests to add**
- `TestAC1_5_OpenRejectsOldGit`: put a fake `git` script that prints `git version 2.30.0` first on `PATH`.
- `TestWorktreesParsesPorcelain`
- `TestStatusPorcelainV2Untracked`
- `TestAC1_1_SnapshotDoesNotTouchWorktree`
- `TestSnapshotIncludesUntrackedAndRespectsGitignore`
- `TestSnapshotFallsBackWithoutIndexCopy`
- `TestMergeTreeCleanAndConflict`
- `TestUpdateRefCASFailsWhenMoved`

**Verification (expected output)**
- `go test ./internal/gitx ./internal/testutil -race -count=1 -v`: every test `PASS`, and both packages end with `ok`.
- `go test ./internal/gitx -run '^$' -bench . -benchtime 5x`: one line each for `BenchmarkSnapshot` and `BenchmarkMergeTree`, with `ns/op`.

**Planned commits**
1. `feat(gitx): run git with a safe environment and version check`
2. `test(testutil): add temporary repo and worktree builders`
3. `feat(gitx): parse worktree list and porcelain v2 status`
4. `feat(gitx): snapshot worktrees through a temporary index`
5. `feat(gitx): wrap merge-tree, commit-tree, merge-base and CAS update-ref`
6. `test(gitx): add snapshot and merge-tree benchmarks`

**Files:** `internal/gitx/*`, `internal/testutil/*`

---

## Phase 2: config, state store and demo steps (∥ Phase 3)
**Goal:** `.crosscheck.toml` loading and detection, the atomic state store, the `init`, `status` and `brief` commands, and the scripted demo steps that later phases verify against.

**Tasks**
- [x] `internal/config`: types, defaults, `Load(path)`, `Validate` and `Detect(repoRoot)` (SPEC §4.2).
- [x] `internal/state`:
  - the types in SPEC §4.6;
  - a `Store` whose `Write` uses temp file, `fsync`, then `rename`, with mode 0600 and directory mode 0700; `Read` rejects unknown versions;
  - a brief ring of 50 and an error ring of 20;
  - delivered markers (`ReadDelivered`, `WriteDelivered`, both atomic).
- [x] `crosscheck init [--force]` (SPEC §4.1).
- [x] `crosscheck status [--json] [--worktree PATH]` and `crosscheck brief --worktree PATH [--json]`, reading the state file. The "no watch running" warning arrives with the watch lock in Phase 4.
- [x] `internal/demo`: the steps in SPEC §12.2 (`setup`, `rename`, `use-old`, `commit-a`, `fix-b`), with exactly the file contents shown there, plus the hidden `crosscheck demo step NAME DIR` command.
- [x] `docs/adr/0003-keep-engine-state-in-a-file.md`.

**Acceptance criteria**
- An invalid duration in config exits 2, with a message naming the field.
- `init` detection matches the SPEC §4.2 table.
- State that's written is read back identically, and concurrent readers never see a partial file.
- After `demo step setup`, `sh check.sh` in `DIR/main` prints `all scripts ran`.
- After `rename` and `use-old`, `sh check.sh` still passes in each worktree on its own.

**Tests to add**
- `TestLoadDefaultsAndValidation` (table-driven)
- `TestDetectStacks`
- `TestStoreAtomicWriteConcurrentReaders`: 100 readers race one writer, and every read parses.
- `TestStoreRejectsUnknownVersion`
- `TestDeliveredMarkerRoundTrip`
- `TestStatusGoldenText` (golden files in `internal/cli/testdata/`)
- `TestDemoStepsBuildScenario`: runs every step, then checks files, branches, and that `sh check.sh` passes in each worktree alone.

**Verification (expected output)**
- `go test ./internal/config ./internal/state ./internal/cli ./internal/demo -race -count=1`: `ok` for all four packages.
- `D=$(mktemp -d) && go run ./cmd/crosscheck demo step setup "$D" && (cd "$D/main" && sh check.sh)`: `all scripts ran`.
- `make build && B="$PWD/bin/crosscheck" && T=$(mktemp -d) && git -C "$T" init -q && printf 'module x\n' > "$T/go.mod" && (cd "$T" && "$B" init)`: the first line is `wrote .crosscheck.toml (detected: go)`.

**Planned commits**
1. `feat(config): load, validate and detect .crosscheck.toml`
2. `feat(state): add atomic state store with briefs and delivered markers`
3. `feat(cli): add init, status and brief commands`
4. `feat(demo): add scripted demo steps and the demo step command`
5. `docs(adr): record the file-based state decision`

**Files:** `internal/config/*`, `internal/state/*`, `internal/cli/*`, `internal/demo/*`, `docs/adr/0003-keep-engine-state-in-a-file.md`

---

## Phase 3: lanes and process runner (∥ Phase 2)
**Goal:** reliable check execution in reusable lanes, with warm dependencies, timeouts, process-group cancellation and per-lane locks.

**Tasks**
- [x] `internal/lane` manages lanes under `<git-common-dir>/crosscheck/lanes/`:
  - create pool lanes `1` to `N` and the `land` lane with `git worktree add --detach`, then `git worktree lock --reason "crosscheck lane"`;
  - reuse existing lanes, and remove pool lanes above the configured count at startup;
  - hold an exclusive `flock` on `<name>.lock` while a lane is in use;
  - expose `Dir()` so discovery can skip lanes.
- [x] Prepare a lane for a commit:
  1. `checkout --force --detach`
  2. `clean -ffdx`, with `-e` for each keep path
  3. hash the lockfiles from `git show <commit>:<path>`, and run `install` only when the hash changes
- [x] Runner:
  - `sh -c` with `Setpgid: true`, and env `CROSSCHECK=1`, `CROSSCHECK_LANE` and `CI=1`;
  - on cancel or timeout, SIGTERM the group, then SIGKILL after 2 s (use `cmd.Cancel` and `cmd.WaitDelay`);
  - capture output in a 64 KiB ring buffer with ANSI stripped;
  - return a `Result` with `TimedOut`.
- [x] `lane.Options` carries check, install, lockfiles, keep and timeout, so `lane` never imports `config`.
- [x] `docs/adr/0004-run-checks-in-lane-worktrees.md`.

**Acceptance criteria**
- AC3.2, runner half: the process group dies within 3 s.
- AC3.3 and AC3.5.
- Two users of one lane never overlap.

**Tests to add**
- `TestAC3_2_CancelKillsProcessGroup`, with a Linux-only build tag:
  1. Start `sh -c 'sleep 30 & sleep 30'`.
  2. Cancel it.
  3. Check `/proc` for survivors within 3 s.
- `TestAC3_3_TimeoutReported`
- `TestLaneKeepsIgnoredPaths`
- `TestAC3_5_InstallOnlyWhenLockfileChanges`
- `TestLaneLockExcludesSecondUser`
- `TestOutputRingBufferStripsANSI`

**Verification (expected output)**
- `go test ./internal/lane -race -count=1 -v`: every test `PASS`, and `TestAC3_2` logs a kill time under 3 s.

**Planned commits**
1. `feat(lane): manage reusable, locked lane worktrees`
2. `feat(lane): prepare lanes with keep paths and lockfile-gated installs`
3. `feat(lane): run checks in process groups with timeout and cancellation`
4. `docs(adr): record the lanes-as-worktrees decision`

**Files:** `internal/lane/*`, `internal/gitx/*` (small additions only), `docs/adr/0004-run-checks-in-lane-worktrees.md`

---

## Phase 4: engine core
**Goal:** watchers, quiet detection, snapshots, generations, merge construction, the job queue, persistent state, and `watch --headless [--once]`.

**Tasks**
- [x] Watchers (SPEC §6.1–6.2): one goroutine per agent, depending on the `Fingerprinter` interface (SPEC §5.3).
- [x] Scheduler: the single owner of engine state, with snapshot scheduling and retry (SPEC §6.3) and generations.
- [x] Merge construction (SPEC §6.4): pairs, base cells and the all-in merge.
- [x] Job queue with priorities and cancellation (SPEC §6.5). Results update cells and `all_in`, and the state file is written after each change.
- [x] Startup: load the previous state (SPEC §5.4).
- [x] `Engine.Tick` and `crosscheck watch --headless [--once]`, with `watch.lock` (SPEC §5.3).
- [x] `status` warns when no watch holds the lock.

**Acceptance criteria**
- AC1.2, AC1.3, AC1.4 (full), AC2.1, AC2.2 and AC2.3.
- The all-in check fails on the demo scenario after `rename` and `use-old`.

**Tests to add**
- `TestAC1_2_DebounceWaitsForQuiet` and `TestAC1_3_SnapshotRetriedWhenFilesChange`, both in synctest with a fake fingerprinter
- `TestAC1_4_DiscoverySkipsLanesAndBase`
- `TestAC2_1_TextConflictCell`
- `TestAC2_2_DifferentFilesNotConflict`
- `TestAC2_3_BehindAndBaseConflict`
- `TestAllInFailsOnDemoScenario` (real git, demo steps)
- `TestCancelOnGenerationBump` (synctest with a fake runner)
- `TestSecondWatchExits3`
- `TestStatePersistsAcrossTicks`

**Verification (expected output)**
- `go test ./internal/engine -race -count=1 -v`: every test `PASS`.
- Run the SPEC §12.3 setup and steps 1–2 with the built binary, then `"$CC" watch --headless --once && "$CC" status --json | jq -r .all_in.result`: `fail`.

**Planned commits**
1. `feat(engine): add worktree watchers with quiet detection`
2. `feat(engine): schedule snapshots with generations and retry`
3. `feat(engine): build pair, base and all-in merges`
4. `feat(engine): run prioritized jobs with cancellation`
5. `feat(engine): load the previous state at startup`
6. `feat(cli): add watch --headless and --once with a single-watch lock`

**Files:** `internal/engine/*`, `internal/cli/*`

---

## Phase 5: attribution and briefs
**Goal:** turn an all-in failure into specific failing pairs, and tell the right agents.

**Tasks**
- [x] Attribution (SPEC §6.6) within `max_attribution_checks`, memoized by base SHA and member snapshot SHAs.
- [x] The flaky retry rule (SPEC §6.5).
- [x] Briefs on transitions (SPEC §6.7):
  - pair, text-conflict and base-move briefs;
  - sanitizing and the 2,000-character cap;
  - `seq` continuing from the loaded state.

**Acceptance criteria:** AC3.1, AC3.4, AC3.6, AC4.4 and AC4.5.

**Tests to add**
- `TestAC3_6_AttributionFindsSinglePair`: table-driven with a fake runner. Cases:
  - 3 and 4 agents
  - one and two failing pairs
  - a member broken on its own
  - a failure that needs 3 branches
  - budget exhaustion
- `TestAC3_1_SemanticConflictDetected` (real git, demo steps)
- `TestAC3_4_FlakyRetryMarksFlaky`
- `TestAC4_4_BriefSanitizedAndCapped`
- `TestAC4_5_BaseMoveBrief`
- `TestBriefOnlyOnTransition`
- `TestBriefSeqContinuesAcrossRuns`

**Verification (expected output)**
- `go test ./internal/engine -race -count=1 -run 'AC3|AC4|Brief' -v`: every test `PASS`.
- SPEC §12.3 steps 1–3 with the built binary: step 3 prints exactly one failing cell whose output contains `user_email`, and `"$CC" status --json | jq '.briefs | length'` prints `2`.

**Planned commits**
1. `feat(engine): attribute all-in failures to pairs`
2. `feat(engine): retry failing checks once and mark flaky passes`
3. `feat(engine): generate sanitized briefs on cell transitions`

**Files:** `internal/engine/*`, `internal/state/*` (only if fields are needed)

---

## Phase 6: agent feedback, hooks and MCP (∥ Phase 7)
**Goal:** agents learn about breakage without the human relaying it.

**Tasks**
- [x] `internal/hook` (SPEC §4.3):
  - parse PostToolUse and Stop payloads, ignoring unknown fields;
  - resolve the agent by longest path prefix;
  - deliver at most the 3 newest undelivered briefs, then update the marker;
  - `stop [--block]` with the `stop_hook_active` guard;
  - always exit 0, and never write to stderr.
- [x] `crosscheck hooks print [--block]`: the SPEC §4.3 snippets, the `claude mcp add` line and the AGENTS.md paragraph.
- [x] `internal/mcpserver`: `crosscheck_status` and `crosscheck_brief` via `mcp.AddTool`. `crosscheck mcp` serves them over stdio.
- [x] Keep this phase's CLI wiring in its own files (`internal/cli/hook.go`, `internal/cli/mcp.go`), so it merges cleanly with Phase 7.

**Acceptance criteria:** AC4.1, AC4.2 and AC4.3.

**Tests to add**
- `TestAC4_1_PostToolUseDeliversOnce` (fixtures in `internal/hook/testdata/*.json`)
- `TestAC4_2_StopBlocksUnlessActive`
- `TestHookNeverFailsOnGarbageInput`
- `TestHookDeliversAtMostThreeBriefs`
- `TestAC4_3_MCPStatusFiltersByWorktree`, using the SDK's in-memory client and server transports (`mcp.NewInMemoryTransports`; confirm the name in the SDK docs)

**Verification (expected output)**
- `go test ./internal/hook ./internal/mcpserver -race -count=1 -v`: every test `PASS`.
- SPEC §12.3 steps 1–4 with the built binary: step 4 prints the brief once, and nothing the second time.

**Planned commits**
1. `feat(hook): deliver briefs through the PostToolUse hook`
2. `feat(hook): add optional blocking Stop hook with loop guard`
3. `feat(cli): add hooks print with settings, MCP and AGENTS.md snippets`
4. `feat(mcpserver): expose status and brief tools over stdio`

**Files:** `internal/hook/*`, `internal/mcpserver/*`, `internal/cli/hook.go`, `internal/cli/mcp.go`

---

## Phase 7: TUI dashboard (∥ Phase 6)
**Goal:** a keyboard-driven matrix that records well on video.

**Tasks**
- [x] `Engine.Recheck(ids ...string)`: marks those agents' snapshots as outdated, so the next cycle re-snapshots them and re-runs their jobs.
- [x] `internal/tui`: a Bubble Tea v2 model fed by the engine subscription.
  - Header, matrix, detail panel and footer exactly as in SPEC §4.5.
  - Empty, loading and error states, and `NO_COLOR`.
  - Keys via `tea.KeyPressMsg`: arrows, `hjkl`, `enter`, `r` and `q`.
- [x] Rendering lives in a pure function, `render(state, ui) string`, so golden tests can render at 100×30.
- [x] `crosscheck watch` without `--headless` starts the TUI and logs to the log file. Keep this wiring in `internal/cli/watch_tui.go`.

**Acceptance criteria:** AC5.1 and AC5.2.

**Tests to add**
- `TestAC5_1_EmptyState`
- `TestMatrixGolden`: clean, text conflict, check failure, checking, stale, flaky and behind cells
- `TestAC5_2_KeyNavigation`
- `TestRerenderOnStateUpdate`
- `TestRecheckResnapshots` (engine)

**Verification (expected output)**
- `go test ./internal/tui ./internal/engine -race -count=1 -v`: every test `PASS`.
- Manual check:
  1. `make build && CC="$PWD/bin/crosscheck" && D=$(mktemp -d) && "$CC" demo step setup "$D" && cd "$D/main" && "$CC" watch`
  2. In a second terminal, run the `rename` and `use-old` steps.
  3. The feat-a × feat-b cell turns red within a few seconds.

**Planned commits**
1. `feat(engine): add Recheck for selected agents`
2. `feat(tui): render the matrix, detail panel and status lines`
3. `feat(tui): handle navigation and recheck keys`
4. `feat(cli): launch the TUI from watch and log to a file`

**Files:** `internal/tui/*`, `internal/engine/*`, `internal/cli/watch_tui.go`

---

## Phase 8: land
**Goal:** finished work reaches main only through a passing check and a compare-and-swap.

**Tasks**
- [x] `Engine.Land` (SPEC §6.8):
  - the land lock;
  - target resolution;
  - the dirty-worktree refusal;
  - notes;
  - `merge --no-ff` in the land lane, then the check;
  - moving base by CAS or `merge --ff-only`;
  - one retry;
  - `--dry-run`.
- [x] `crosscheck land` prints the notes, then the `landed` line.
- [x] TUI `l` key: confirm, call `Land`, then show the result in the footer.
- [x] `docs/adr/0005-land-with-merge-commits.md`.
- [x] Add every user-visible feature so far to the CHANGELOG `Unreleased` section.

**Acceptance criteria:** AC5.3, AC5.4, AC5.5, AC5.6 and AC5.7.

**Tests to add**
- `TestAC5_3_LandCreatesMergeCommitAndMovesBase`
- `TestAC5_4_RetryOnceThenFail`: a fake runner hook moves base during the check
- `TestAC5_5_RefusesDirtyWorktree`
- `TestAC5_6_FastForwardsCheckedOutBase`
- `TestAC5_6_RefusesDirtyBaseWorktree`
- `TestAC5_7_NotesFailingCells`
- `TestLandLockSerializesLands`

**Verification (expected output)**
- `go test ./internal/engine -race -count=1 -run 'AC5|Land' -v`: every test `PASS`.
- SPEC §12.3 steps 1–8 with the built binary: each step matches its expected output.

**Planned commits**
1. `feat(engine): land branches with merge commits and CAS ref updates`
2. `feat(cli): add land command with dry run and notes`
3. `feat(tui): land the selected branch after confirmation`
4. `docs(adr): record landing with merge commits`
5. `docs: update changelog for v1 features`

**Files:** `internal/engine/*`, `internal/cli/*`, `internal/tui/*`, `docs/adr/0005-land-with-merge-commits.md`, `CHANGELOG.md`

---

## Phase 9: demo command and end-to-end test
**Goal:** anyone reaches the magic moment in 30 seconds with only git installed, and the main flow is proven end to end.

**Tasks**
- [x] `crosscheck demo [--keep] [--headless]` (SPEC §4.7):
  - the temp repo, the engine, and the TUI with a narration line (plain lines with `--headless`);
  - the timeline, the 30 s waits, and cleanup;
  - `internal/demo` declares the engine interface it needs (subscribe, land).
- [x] `internal/e2e/e2e_test.go`: build the binary into `t.TempDir()`, then run SPEC §12.3 steps 1–8 against it, asserting every expected output.
- [x] `demo/crosscheck.tape` for VHS. *(GIF not recorded: VHS, ttyd and ffmpeg aren't installed here; the human records it, see PROGRESS.)* Install VHS by following its README; it needs `ttyd` and `ffmpeg`.
  1. Record `crosscheck demo` at 1200×700 to `demo/out/crosscheck.gif`.
  2. Copy the final GIF to `docs/crosscheck.gif`.
  3. If VHS can't run here, tell the human; they'll record the GIF by hand.

**Acceptance criteria**
- AC5.8.
- `TestE2EMainFlow` passes locally and in CI.

**Tests to add**
- `TestE2EMainFlow`
- `TestAC5_8_DemoHeadlessFinishes`: runs `demo --headless` and checks the narration order, and that it finishes within 60 s

**Verification (expected output)**
- `make e2e`: `--- PASS: TestE2EMainFlow`.
- `make build && ./bin/crosscheck demo --headless`: the SPEC §4.7 narration lines in order, ending with the line that starts `Demo finished.`, and exit 0.

**Planned commits**
1. `feat(demo): play the scripted tour in crosscheck demo`
2. `test(e2e): automate the main flow against the built binary`
3. `build(demo): add a VHS tape for the README GIF`

**Files:** `internal/demo/*`, `internal/tui/*`, `internal/cli/*`, `internal/e2e/*`, `demo/crosscheck.tape`, `docs/crosscheck.gif`

---

## Phase 10: hardening, README, release v1.0.0
**Goal:** a release that installs in one step and reaches the magic moment in under two minutes on a clean machine.

**Tasks**
- [x] Hardening:
  - run `go test -race -count=5 ./...` to shake out flaky tests;
  - run SPEC §12.3 by hand;
  - re-run the benchmarks.

  Each fix lands first, as its own `fix:` commit with a regression test.
- [x] README, final version:
  - a one-sentence pitch and the GIF;
  - a 60-second quickstart: the SPEC §10 one-liner, `crosscheck demo`, then `crosscheck init`, `crosscheck watch` and `crosscheck hooks print`;
  - "How it works", with the SPEC §5 diagram;
  - configuration reference and agent integration;
  - limitations, including the subset assumption (SPEC §6.6) and the text-conflict limitation (SPEC §6.4);
  - security note, measured performance, and roadmap (SPEC §3.2).
- [x] `docs/launch/`, as drafts for the human to edit:
  - `demo-script.md`: at most 60 seconds, with the hook in the first 3 seconds
  - `x-thread.md`
  - `linkedin-post.md`
- [x] `.goreleaser.yaml` and `.github/workflows/release.yml` exactly as in SPEC §9.5. If the human chose Homebrew, add the tap following the current GoReleaser Homebrew docs.
- [x] Install GoReleaser (`go install github.com/goreleaser/goreleaser/v2@latest`), then run `goreleaser check` and `goreleaser release --snapshot --clean`. *(Installed `v2.20.3` in `bin/tools/goreleaser` and `goreleaser release --snapshot --clean` succeeded with all 4 archives + `checksums.txt`; `goreleaser check` passes now that `origin` exists.)*
- [x] Clean-machine test: *(The human ran it with `sudo docker` on 2026-11-30: `crosscheck demo --headless` from the snapshot archive finished in 25.1 s inside `ubuntu:24.04`; see PROGRESS.)*
  1. `docker run --rm -it -v "$PWD/dist:/dist:ro" ubuntu:24.04 bash`
  2. Install `git` and `ca-certificates`.
  3. `mkdir -p ~/.local/bin && tar -xzf /dist/crosscheck_linux_amd64.tar.gz -C ~/.local/bin crosscheck`
  4. Time `~/.local/bin/crosscheck demo` from the first command.
- [x] CHANGELOG: rename `Unreleased` to `1.0.0 - 2026-12-08`. *(Dated 2026-11-30, the actual release date.)*
- [x] Release, after the human merges this PR and approves (a short follow-up session): *(Released 2026-12-01; the one-liner was repeated in a clean `env -i` environment, not in Docker; see PROGRESS.)*
  1. On an up-to-date main: `git tag -a v1.0.0 -m "v1.0.0"` and `git push origin v1.0.0`.
  2. Confirm the workflow publishes four archives and `checksums.txt`.
  3. Repeat the clean-machine test with the real one-liner from SPEC §10.

**Acceptance criteria**
- `TestE2EMainFlow` passes in CI.
- `goreleaser check` passes.
- In the clean container, the red cell appears less than 2 minutes after the first command.
- The README renders on GitHub with the GIF and the diagram.
- The v1.0.0 release has four archives and `checksums.txt`.

**Tests to add:** a regression test with every hardening fix. No new feature tests.

**Verification (expected output)**
- `go test -race -count=5 ./...`: `ok` for every package.
- `goreleaser check`: reports the configuration as valid.
- `goreleaser release --snapshot --clean`: `dist/` contains these four archives:
  - `crosscheck_linux_amd64.tar.gz`
  - `crosscheck_linux_arm64.tar.gz`
  - `crosscheck_darwin_amd64.tar.gz`
  - `crosscheck_darwin_arm64.tar.gz`
- `gh release view v1.0.0`: lists the same four archives, plus `checksums.txt`.

**Planned commits** (after any `fix:` commits)
1. `docs: write the v1 README with quickstart and architecture`
2. `docs: add launch drafts`
3. `build: add GoReleaser config and release workflow`
4. `docs: release 1.0.0 in changelog`

**Files:** `README.md`, `docs/launch/*`, `.goreleaser.yaml`, `.github/workflows/release.yml`, `CHANGELOG.md`, plus any files the fixes touch
