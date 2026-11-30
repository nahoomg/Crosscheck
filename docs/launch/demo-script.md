# Demo video script (draft, under 60 seconds)

Screen recording of `crosscheck demo` in a 1200×700 terminal, with voice-over. Times are approximate; the tour paces itself.

| Time | On screen | Voice-over |
|---|---|---|
| 0–3 s | Two worktree panes; then the dashboard with two green cells | "Your agents' code merges cleanly. It still doesn't build." |
| 3–8 s | `crosscheck demo` starts; the matrix shows feat-a and feat-b, all ✓ | "Two agents, two worktrees. Crosscheck snapshots both without touching them." |
| 8–14 s | feat-a renames `user_email`; feat-b adds a call to the old name | "One renames a function. The other adds a call to the old name. Different files, so git sees no conflict." |
| 14–22 s | The feat-a × feat-b cell turns red; the detail panel shows feat-b's brief | "Crosscheck runs your own check on the merged code. It fails, and feat-b's agent gets this brief on its next tool call." |
| 22–32 s | feat-a lands; main stays green; feat-b's base cell turns red | "Landing only happens when the merge passes. feat-a lands, and feat-b learns that main moved." |
| 32–42 s | feat-b rebases and switches names; every cell turns green; feat-b lands | "feat-b adapts. Everything's green, and feat-b lands too. main was never red." |
| 42–55 s | `crosscheck init`, `crosscheck watch`, `crosscheck hooks print` typed in a real repo | "It's one Go binary. Point it at your repo, add a hook, and let your agents work in parallel safely." |
| 55–60 s | Repo URL | "Crosscheck. Open source, MIT." |

Notes:
- Open on the red cell for the thumbnail: it's the hook.
- Keep the terminal font large (16 pt or more) so the cell glyphs read on a phone.
