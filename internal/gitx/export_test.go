package gitx

import "context"

// Exports for the external test package.

func (r *Repo) SnapshotFrom(ctx context.Context, wt Worktree, msg, srcIndex string) (string, error) {
	return r.snapshot(ctx, wt, msg, srcIndex)
}

func ParseWorktrees(out string) ([]Worktree, error) { return parseWorktrees(out) }

func ParseStatus(out string) (string, []StatusEntry, error) { return parseStatus(out) }

func ParseVersion(s string) (major, minor int, version string, ok bool) { return parseVersion(s) }
