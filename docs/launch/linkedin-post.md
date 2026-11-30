# LinkedIn post (draft)

More developers now run several AI coding agents at once, each in its own git worktree. Worktrees stop the agents from overwriting each other's files, and that same isolation hides integration problems until merge time.

The failure is easy to miss: one agent renames a function and updates its callers, while another adds a new call to the old name. They touched different files, so git reports no conflict, and the merged code doesn't build.

I've released Crosscheck, an open-source tool that catches this while the agents are still working:

• It snapshots every agent's uncommitted work without touching their worktrees.
• It merges the snapshots in memory and runs the project's own check on the result.
• When a merge fails, it finds the pair of branches responsible and tells those agents directly, through a Claude Code hook, an MCP server, or JSON for any other agent.
• `crosscheck land` merges a finished branch only after that exact merge passes the check, so the main branch stays green.

It's a single Go binary for Linux and macOS, it makes no network or LLM calls, and it's MIT licensed. `crosscheck demo` shows the whole loop in about 30 seconds in a throwaway repository.

github.com/nahoomg/crosscheck

#golang #developertools #aiagents #git
