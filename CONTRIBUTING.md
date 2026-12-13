# Contributing

Thanks for helping with Crosscheck. This page covers bug reports, setup, the checks every change must pass, and how changes land.

## Bugs and ideas

Open an [issue](https://github.com/nahoomg/crosscheck/issues/new/choose) with the bug or feature form. For a bug, include `crosscheck version`, your OS and git version, and the smallest steps that show it. Report security problems privately instead; see [SECURITY.md](SECURITY.md).

## Setup

You need Go 1.26 or later (the toolchain used for development is 1.27), git 2.38 or later, `make` and `jq`. Linux and macOS are supported.

```bash
make tools   # installs golangci-lint into bin/tools/
make build   # writes bin/crosscheck
```

## Checks

Run this before every commit:

```bash
make check   # go vet, golangci-lint, then go test -race ./...
```

Other useful commands:

| Command | What it does |
|---|---|
| `go test ./internal/engine -run TestName -count=1 -v` | runs one test |
| `make fmt` | formats with gofumpt and goimports |
| `make e2e` | runs the end-to-end test against the built binary |
| `go test ./... -update` | refreshes golden files |

Tests use real git in temporary repositories and never touch your own repos or git config. They need no network.

## Commits

- [Conventional Commits](https://www.conventionalcommits.org/): `feat:`, `fix:`, `test:`, `refactor:`, `docs:`, `build:`, `ci:` or `chore:`.
- One logical change per commit, in the imperative mood, with a subject of at most 72 characters.
- Every commit builds and passes `make check`, and each `feat` commit includes its tests.

## Pull requests

1. Branch from an up-to-date `main`.
2. Open a pull request. Its description maps each requirement to the test that proves it.
3. CI must pass. Pull requests are merged with a merge commit; squash and rebase merges are disabled.

## Project docs

| File | What it holds |
|---|---|
| [docs/SPEC.md](docs/SPEC.md) | The design: behaviour, acceptance criteria and architecture |
| [docs/adr/](docs/adr/) | Decisions that are hard to reverse, and why. Add one when a change makes such a decision. |
| [docs/PLAN.md](docs/PLAN.md), [docs/PROGRESS.md](docs/PROGRESS.md) | The phase plan v1.0.0 was built from, and the log of each session |
| [CLAUDE.md](CLAUDE.md) | Rules for coding agents working in this repository |
