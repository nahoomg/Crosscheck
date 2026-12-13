# Security policy

## Supported versions

Fixes go into the latest 1.x release.

## Reporting a vulnerability

Please report security problems privately, not in a public issue. On the repository's **Security** tab, choose **Report a vulnerability**. If you don't see that button, open an issue that asks for a private contact, without any details.

Include the Crosscheck version (`crosscheck version`), your OS and git version, and the steps to reproduce.

## Scope

Crosscheck runs two commands from the repository it watches: `check` and `install` in `.crosscheck.toml`. That's by design, and it's the same trust as running `make test` in a repository you cloned, so a report that only shows a repository's own check running isn't a vulnerability.

These are in scope, for example:

- Crosscheck writing to an agent's worktree, index or branch.
- Running any command from the repository other than `check` and `install`.
- `crosscheck land` moving base without a passing check, or overwriting a base that moved.
- State files or logs that other local users can read.
- Hook or MCP output that isn't sanitized, or that echoes the hook's input back.
