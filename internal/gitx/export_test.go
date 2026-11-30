package gitx

// Exports for the external test package.

func ParseWorktrees(out string) ([]Worktree, error) { return parseWorktrees(out) }

func ParseStatus(out string) (string, []StatusEntry, error) { return parseStatus(out) }

func ParseVersion(s string) (major, minor int, version string, ok bool) { return parseVersion(s) }
