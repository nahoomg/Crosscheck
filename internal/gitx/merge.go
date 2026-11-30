package gitx

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrRefMoved means a compare-and-swap ref update failed because the ref no
// longer had the expected value.
var ErrRefMoved = errors.New("ref moved")

// ErrNotFastForward means a fast-forward merge was refused because the
// branch has commits the target lacks.
var ErrNotFastForward = errors.New("not a fast-forward")

// MergeResult is the outcome of an in-memory merge.
type MergeResult struct {
	Tree      string   // the merged tree; with conflicts it contains markers
	Clean     bool     // false when there are text conflicts
	Conflicts []string // conflicted paths, in git's order
}

// MergeTree merges two commits in memory with `git merge-tree --write-tree`,
// without touching any worktree or index.
func (r *Repo) MergeTree(ctx context.Context, ours, theirs string) (MergeResult, error) {
	out, err := run(ctx, r.top, nil, "merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", ours, theirs)
	if err != nil && exitCode(err) != 1 {
		return MergeResult{}, fmt.Errorf("merging %s and %s: %w", Short(ours), Short(theirs), err)
	}
	return parseMergeTree(string(out), err == nil)
}

// parseMergeTree parses merge-tree's -z --name-only output: the tree, then
// one NUL-terminated path per conflicted file.
func parseMergeTree(out string, clean bool) (MergeResult, error) {
	fields := strings.Split(out, "\x00")
	if len(fields) == 0 || fields[0] == "" {
		return MergeResult{}, fmt.Errorf("parsing merge-tree output %q", out)
	}
	res := MergeResult{Tree: fields[0], Clean: clean}
	if clean {
		return res, nil
	}
	seen := map[string]bool{}
	for _, p := range fields[1:] {
		if p != "" && !seen[p] {
			seen[p] = true
			res.Conflicts = append(res.Conflicts, p)
		}
	}
	return res, nil
}

// MergeBase returns the best common ancestor of two commits.
func (r *Repo) MergeBase(ctx context.Context, a, b string) (string, error) {
	sha, err := line(ctx, r.top, nil, "merge-base", a, b)
	if err != nil {
		return "", fmt.Errorf("finding the merge base of %s and %s: %w", Short(a), Short(b), err)
	}
	return sha, nil
}

// IsAncestor reports whether commit a is an ancestor of (or equal to) b.
func (r *Repo) IsAncestor(ctx context.Context, a, b string) (bool, error) {
	_, err := run(ctx, r.top, nil, "merge-base", "--is-ancestor", a, b)
	switch {
	case err == nil:
		return true, nil
	case exitCode(err) == 1:
		return false, nil
	default:
		return false, fmt.Errorf("comparing %s with %s: %w", Short(a), Short(b), err)
	}
}

// RevParse resolves a revision to a commit SHA.
func (r *Repo) RevParse(ctx context.Context, rev string) (string, error) {
	sha, err := line(ctx, r.top, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", rev, err)
	}
	return sha, nil
}

// UpdateRefCAS moves ref to newSHA only if it still points at oldSHA. It
// returns an error wrapping ErrRefMoved when the ref has moved.
func (r *Repo) UpdateRefCAS(ctx context.Context, ref, newSHA, oldSHA string) error {
	_, err := run(ctx, r.top, nil, "update-ref", ref, newSHA, oldSHA)
	if err == nil {
		return nil
	}
	var ge *Error
	if errors.As(err, &ge) && strings.Contains(ge.Stderr, "but expected") {
		return fmt.Errorf("updating %s: %w: %w", ref, ErrRefMoved, err)
	}
	return fmt.Errorf("updating %s: %w", ref, err)
}

// ChangedFiles lists the paths commit changes relative to its merge base
// with base: the files an agent touched, ignoring what base did since.
// Renames are listed as a deletion and an addition.
func (r *Repo) ChangedFiles(ctx context.Context, base, commit string) ([]string, error) {
	out, err := run(ctx, r.top, nil, "diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", base+"..."+commit, "--")
	if err != nil {
		return nil, fmt.Errorf("listing files changed between %s and %s: %w", Short(base), Short(commit), err)
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

// LogSubjects returns up to n commit subjects in from..to, newest first.
// With firstParent, merged branches contribute only their merge commit.
func (r *Repo) LogSubjects(ctx context.Context, from, to string, n int, firstParent bool) ([]string, error) {
	args := []string{"log", "--format=%s", "-n", strconv.Itoa(n)}
	if firstParent {
		args = append(args, "--first-parent")
	}
	out, err := line(ctx, r.top, nil, append(args, from+".."+to, "--")...)
	if err != nil {
		return nil, fmt.Errorf("reading commits between %s and %s: %w", Short(from), Short(to), err)
	}
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\n"), nil
}

// MergeCommit creates a merge commit for tree with the given parents,
// authored and committed by the user's own git identity, as git merge
// would. Landing uses it; snapshots and check merges use CommitTree.
func (r *Repo) MergeCommit(ctx context.Context, tree string, parents []string, msg string) (string, error) {
	args := []string{"commit-tree", tree}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	sha, err := line(ctx, r.top, nil, append(args, "-m", msg)...)
	if err != nil {
		return "", fmt.Errorf("creating merge commit %q: %w", msg, err)
	}
	return sha, nil
}

// FastForward moves the branch checked out in the worktree at dir to
// commit with git merge --ff-only, updating its index and files. It returns
// an error wrapping ErrNotFastForward when the branch has moved past commit's
// parent.
func (r *Repo) FastForward(ctx context.Context, dir, commit string) error {
	_, err := run(ctx, dir, nil, "merge", "--ff-only", "--quiet", commit)
	if err == nil {
		return nil
	}
	var ge *Error
	if errors.As(err, &ge) && strings.Contains(strings.ToLower(ge.Stderr), "not possible to fast-forward") {
		return fmt.Errorf("fast-forwarding %s: %w: %w", dir, ErrNotFastForward, err)
	}
	return fmt.Errorf("fast-forwarding %s: %w", dir, err)
}
