package gitx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// identity is the author and committer of every commit Crosscheck creates.
// The fixed dates make the same content produce the same SHA in any process,
// which "snapshot unchanged" checks and memoization rely on (SPEC §6.3).
func identity() []string {
	return []string{
		"GIT_AUTHOR_NAME=crosscheck", "GIT_AUTHOR_EMAIL=crosscheck@localhost",
		"GIT_COMMITTER_NAME=crosscheck", "GIT_COMMITTER_EMAIL=crosscheck@localhost",
		"GIT_AUTHOR_DATE=2000-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z",
	}
}

// SnapshotRef is the ref that keeps a worktree's latest snapshot alive.
func SnapshotRef(id string) string { return "refs/crosscheck/snapshots/" + id }

// Snapshot records the worktree's current files, including untracked files
// that aren't ignored, as a commit whose parent is HEAD (SPEC §6.3). It never
// writes to the worktree, its index or its branch: it works on a copy of the
// index named by GIT_INDEX_FILE. A clean worktree's snapshot is its HEAD.
func (r *Repo) Snapshot(ctx context.Context, wt Worktree, msg string) (string, error) {
	index, err := line(ctx, wt.Path, nil, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return "", fmt.Errorf("locating the index of %s: %w", wt.Path, err)
	}
	return r.snapshot(ctx, wt, msg, index)
}

// snapshot is Snapshot with the index to copy given explicitly, so tests can
// exercise the fallback.
func (r *Repo) snapshot(ctx context.Context, wt Worktree, msg, srcIndex string) (string, error) {
	head, entries, err := status(ctx, wt.Path)
	if err != nil {
		return "", err
	}
	ref := SnapshotRef(wt.ID)
	if len(entries) == 0 {
		if head == "" {
			return "", fmt.Errorf("snapshotting %s: the worktree has no commits", wt.Path)
		}
		if _, err := run(ctx, r.top, nil, "update-ref", ref, head); err != nil {
			return "", fmt.Errorf("recording snapshot of %s: %w", wt.Path, err)
		}
		return head, nil
	}

	dir := filepath.Join(r.StateDir(), "index")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("creating %s: %w", dir, err)
	}
	tmp := filepath.Join(dir, wt.ID)
	env := []string{"GIT_INDEX_FILE=" + tmp}

	// Seeding from the agent's index lets git skip hashing unchanged files.
	// git replaces the index atomically, so reading it is safe.
	seeded := copyIndex(srcIndex, tmp) == nil
	if !seeded {
		if err := readTree(ctx, wt.Path, env, head, tmp); err != nil {
			return "", err
		}
	}
	if _, err := run(ctx, wt.Path, env, "add", "-A"); err != nil {
		if !seeded {
			return "", fmt.Errorf("staging %s: %w", wt.Path, err)
		}
		// git rejected the copy; rebuild from HEAD, which re-hashes every file.
		if err := readTree(ctx, wt.Path, env, head, tmp); err != nil {
			return "", err
		}
		if _, err := run(ctx, wt.Path, env, "add", "-A"); err != nil {
			return "", fmt.Errorf("staging %s: %w", wt.Path, err)
		}
	}
	tree, err := line(ctx, wt.Path, env, "write-tree")
	if err != nil {
		return "", fmt.Errorf("writing the snapshot tree of %s: %w", wt.Path, err)
	}
	var parents []string
	if head != "" {
		parents = []string{head}
	}
	commit, err := r.CommitTree(ctx, tree, parents, msg)
	if err != nil {
		return "", err
	}
	if _, err := run(ctx, r.top, nil, "update-ref", ref, commit); err != nil {
		return "", fmt.Errorf("recording snapshot of %s: %w", wt.Path, err)
	}
	return commit, nil
}

// CommitTree creates a commit for tree with the given parents, authored by
// Crosscheck's fixed identity and date.
func (r *Repo) CommitTree(ctx context.Context, tree string, parents []string, msg string) (string, error) {
	args := []string{"commit-tree", "--no-gpg-sign", tree}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	args = append(args, "-m", msg)
	sha, err := line(ctx, r.top, identity(), args...)
	if err != nil {
		return "", fmt.Errorf("creating a commit for tree %s: %w", Short(tree), err)
	}
	return sha, nil
}

// readTree resets the temporary index to HEAD, or to empty when HEAD is unborn.
func readTree(ctx context.Context, wt string, env []string, head, tmp string) error {
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("removing %s: %w", tmp, err)
	}
	args := []string{"read-tree", "--empty"}
	if head != "" {
		args = []string{"read-tree", head}
	}
	if _, err := run(ctx, wt, env, args...); err != nil {
		return fmt.Errorf("seeding the snapshot index of %s: %w", wt, err)
	}
	return nil
}

// copyIndex copies src to dst, keeping src's modification time so git's
// racy-entry detection behaves as it would on the original.
func copyIndex(src, dst string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read-only; a close error loses nothing
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
	}()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return os.Chtimes(dst, fi.ModTime(), fi.ModTime())
}
