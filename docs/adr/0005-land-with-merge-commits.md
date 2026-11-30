# 0005. Land with merge commits and a compare-and-swap

- **Status:** accepted
- **Date:** 2026-11-30

## Context
Crosscheck's promise is that the base branch stays green while branches land one at a time (SPEC §1). Merging a finished branch must therefore check the exact commit that base will point to, and base must not move to it if someone else moved base meanwhile: a check of "old base + branch" says nothing about "new base + branch". Landing can start from the CLI or the TUI, and the base branch may be checked out in a worktree, where moving the ref alone would leave its files and index behind.

## Decision
`crosscheck land` (and the TUI's `L` key) creates a merge commit with parents (base tip, branch tip), runs the check on that commit in the dedicated `land` lane, and moves base to it only if base still points at the old tip (SPEC §6.8).

Details that matter:
- **One land at a time:** an `flock` on `land.lock` serializes lands from any process.
- **Refusals:** a target worktree with uncommitted changes is refused before anything runs. So is a base worktree with uncommitted changes, both before the check and again before moving.
- **The merge:** `git merge-tree --write-tree` (the same `ort` merge `git merge` uses), then `git commit-tree` with the user's own identity and the message `Merge branch '<branch>' (crosscheck land)`. The land lane checks that commit out and runs the check there.
- **Moving base:** when base isn't checked out, `git update-ref refs/heads/<base> <new> <old>`, which fails if base moved. When it's checked out in a clean worktree, `git merge --ff-only` in that worktree, after confirming its HEAD is still the old tip.
- **Retry:** if base moved, land rebuilds the merge on the new tip and checks again, once. A second move fails with `base moved twice while landing; run land again`.

## Alternatives considered
- **Rebase or squash the branch onto base:** linear history, but it rewrites the agent's commits, so the agent's worktree no longer matches what landed. Merge commits keep both histories intact and record the land.
- **`git merge` inside the land lane:** what SPEC §6.8 sketches. The result is the same commit for ordinary merges, but it needs direct control of the lane's worktree alongside the runner that already owns it. Building the merge with plumbing keeps `lane.Runner` as landing's only lane dependency and keeps the merge out of any worktree until it's checked.
- **Moving base without a compare-and-swap:** simpler, but a concurrent push or land would be silently overwritten by a merge nobody checked.
- **A remote merge queue:** strong guarantees, but it needs a server or a hosted service, and v1 is local-only (SPEC §3.3).

## Consequences
- Base only ever points at commits whose merged content passed the check, provided nothing outside Crosscheck moves it unchecked.
- History shows every land as a merge commit naming the branch, and the first-parent chain of base is the landing order.
- A busy base can make a land fail after two moves. That's reported plainly, and running land again starts over.
- Hooks that `git merge` would run (such as `pre-merge-commit`) don't run, because the merge is built with plumbing. The check is the gate instead.
