# X thread (draft)

**1/**
Running several coding agents in git worktrees? Their branches can merge without a single conflict and still break the build.

I built Crosscheck to catch that while they're still working. 🧵 [demo GIF]

**2/**
The classic case: agent A renames a function and updates its callers. Agent B adds a new call to the old name.

Different files, so git is happy. The merge doesn't compile.

**3/**
Crosscheck snapshots every worktree's uncommitted work without touching it, merges the snapshots in memory with `git merge-tree`, and runs *your* check (`go build`, `tsc`, your tests) on the merged code in scratch worktrees.

**4/**
When the merge of everyone fails, it narrows it down to the pairs of branches that fail together, and tells those agents through a Claude Code hook, an MCP tool, or JSON for any other agent.

The agent finds out on its next tool call, not at merge time.

**5/**
`crosscheck land` merges a finished branch only after that exact merge passes the check, then moves main with a compare-and-swap.

Branches land one at a time and main stays green.

**6/**
One Go binary, no LLM calls, no network. Linux and macOS.

Try it in 30 seconds with nothing but git:
`crosscheck demo`

github.com/nahoomg/crosscheck
