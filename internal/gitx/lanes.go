package gitx

import (
	"context"
	"fmt"
)

// AddDetachedWorktree creates a worktree at path with HEAD detached at the
// current commit and no files checked out. Lanes check out their commit
// later, so this avoids a second checkout.
func (r *Repo) AddDetachedWorktree(ctx context.Context, path string) error {
	if _, err := run(ctx, r.top, nil, "worktree", "add", "--quiet", "--detach", "--no-checkout", path); err != nil {
		return fmt.Errorf("adding worktree %s: %w", path, err)
	}
	return nil
}

// LockWorktree marks the worktree at path as locked, so git never prunes it.
func (r *Repo) LockWorktree(ctx context.Context, path, reason string) error {
	if _, err := run(ctx, r.top, nil, "worktree", "lock", "--reason", reason, path); err != nil {
		return fmt.Errorf("locking worktree %s: %w", path, err)
	}
	return nil
}

// UnlockWorktree removes the lock from the worktree at path.
func (r *Repo) UnlockWorktree(ctx context.Context, path string) error {
	if _, err := run(ctx, r.top, nil, "worktree", "unlock", path); err != nil {
		return fmt.Errorf("unlocking worktree %s: %w", path, err)
	}
	return nil
}

// RemoveWorktree deletes the worktree at path, even when it's dirty or
// locked.
func (r *Repo) RemoveWorktree(ctx context.Context, path string) error {
	if _, err := run(ctx, r.top, nil, "worktree", "remove", "--force", "--force", path); err != nil {
		return fmt.Errorf("removing worktree %s: %w", path, err)
	}
	return nil
}

// PruneWorktrees forgets worktrees whose directories are gone.
func (r *Repo) PruneWorktrees(ctx context.Context) error {
	if _, err := run(ctx, r.top, nil, "worktree", "prune"); err != nil {
		return fmt.Errorf("pruning worktrees: %w", err)
	}
	return nil
}

// CheckoutDetached replaces the files of the worktree at dir with commit,
// discarding local changes, and detaches its HEAD there.
func (r *Repo) CheckoutDetached(ctx context.Context, dir, commit string) error {
	if _, err := run(ctx, dir, nil, "checkout", "--quiet", "--force", "--detach", commit); err != nil {
		return fmt.Errorf("checking out %s in %s: %w", Short(commit), dir, err)
	}
	return nil
}

// Clean deletes untracked and ignored files in the worktree at dir, except
// paths matching the keep patterns.
func (r *Repo) Clean(ctx context.Context, dir string, keep []string) error {
	args := []string{"clean", "-ffdxq"}
	for _, k := range keep {
		args = append(args, "-e", k)
	}
	if _, err := run(ctx, dir, nil, args...); err != nil {
		return fmt.Errorf("cleaning %s: %w", dir, err)
	}
	return nil
}

// BlobID returns the object ID of path in commit, or "" when commit has no
// such file. The ID changes exactly when the file's content changes.
func (r *Repo) BlobID(ctx context.Context, commit, path string) (string, error) {
	out, err := line(ctx, r.top, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", commit+":"+path)
	switch {
	case err == nil:
		return out, nil
	case exitCode(err) == 1:
		return "", nil
	default:
		return "", fmt.Errorf("looking up %s in %s: %w", path, Short(commit), err)
	}
}
