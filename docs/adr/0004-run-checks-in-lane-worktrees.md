# 0004. Run checks in lane worktrees

- **Status:** accepted
- **Date:** 2026-11-30

## Context
Crosscheck runs the project's own check (`go build ./...`, `pnpm tsc --noEmit`, …) on merge commits that exist only as git objects. The check needs real files on disk, and it must never run in, or change, an agent's worktree (SPEC §3.3). Checks run often, so setup must be cheap: a fresh clone or a full checkout per check would take longer than many checks do, and reinstalling dependencies each time would take longer still. Several checks may run at once (`lanes` up to 8), and `crosscheck land` needs a place of its own.

## Decision
Each check runs in a **lane**: a detached git worktree of the user's repository under `<git-common-dir>/crosscheck/lanes/<name>`. Pool lanes are named `1` to `8`; `land` is reserved for landing.

- **Creation:** `git worktree add --detach --no-checkout`, then `git worktree lock --reason "crosscheck lane"`, so `git worktree prune` never removes a lane.
- **Reuse:** lanes persist between runs. Preparing a lane is `git checkout --force --detach <commit>`, then `git clean -ffdx` with `-e` for each `keep` path, so ignored dependency directories such as `node_modules` survive.
- **Installs:** the `install` command runs only when the lockfiles at the commit differ from the lane's last successful install. The lane records that in `<name>.install`.
- **Exclusion:** an exclusive `flock` on `<name>.lock` covers each use of a lane. The kernel releases it if the process dies.
- **Processes:** checks run as `sh -c` in their own process group. Cancelling or timing out sends SIGTERM to the group, then SIGKILL after 2 s. Anything left in the group when the check ends is killed.

## Alternatives considered
- **Temporary directories with `git archive` or a fresh checkout per check:** simple isolation, but every check pays for a full checkout and a cold dependency install.
- **Separate clones:** isolated object stores mean every snapshot and merge commit must be fetched into the clone first, and disk use multiplies.
- **Running checks in the agent's worktree:** breaks the rule that the engine never writes to an agent's worktree, and the check would see the agent's half-written files.
- **Containers or overlay filesystems:** stronger isolation and faster resets, but they need Docker or root, and work only on some platforms. overlayfs-backed lanes stay on the stretch list (SPEC §3.2).

## Consequences
- Checkouts are incremental (git only rewrites files that differ) and dependencies stay warm, so a check costs about what it costs in the developer's own tree.
- Lanes live inside the git directory, so `git status` never shows them, but discovery must skip them (SPEC §6.1), and `git worktree list` shows them as locked.
- Ignored files outside `keep` are deleted before every check, so a check can't pass because of a stale build artefact.
- Checks share the user's machine. With `lanes = 1` (the default), concurrent checks never fight over ports or caches; users who raise it accept that risk.
