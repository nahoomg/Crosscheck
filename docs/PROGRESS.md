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
