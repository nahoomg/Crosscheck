package gitx

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
)

// Worktree is one entry of `git worktree list`.
type Worktree struct {
	ID       string // first 8 hex characters of the SHA-256 of Path
	Path     string
	Head     string // commit SHA, or "" when HEAD is unborn
	Branch   string // short branch name, or "" when detached
	Bare     bool
	Detached bool
	Locked   bool
	Prunable bool
}

// Label names a worktree for people: its branch, or its short HEAD SHA when
// HEAD is detached.
func (w Worktree) Label() string {
	if w.Branch != "" {
		return w.Branch
	}
	return Short(w.Head)
}

// WorktreeID returns the identifier SPEC §4.6 defines for a worktree path.
func WorktreeID(path string) string {
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:])[:8]
}

// Short abbreviates a commit SHA to 7 characters.
func Short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// Agents returns the worktrees that are agents (SPEC §6.1): all of them
// except bare and prunable entries, lanes under lanesDir, and any worktree
// with the base branch checked out.
func Agents(wts []Worktree, lanesDir, base string) []Worktree {
	var agents []Worktree
	for _, w := range wts {
		if w.Bare || w.Prunable || w.Branch == base || within(w.Path, lanesDir) {
			continue
		}
		agents = append(agents, w)
	}
	return agents
}

// within reports whether path is dir or inside it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// DetectBase guesses the branch agents land on (SPEC §4.2): origin's default
// branch, else the branch checked out in the main worktree, else "main".
func (r *Repo) DetectBase(ctx context.Context) string {
	if ref, err := line(ctx, r.top, nil, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil {
		if b, ok := strings.CutPrefix(ref, "origin/"); ok && b != "" {
			return b
		}
	}
	// git lists the main worktree first.
	if wts, err := r.Worktrees(ctx); err == nil && len(wts) > 0 && wts[0].Branch != "" {
		return wts[0].Branch
	}
	return "main"
}

// Worktrees lists the repository's worktrees, including the main one.
func (r *Repo) Worktrees(ctx context.Context) ([]Worktree, error) {
	out, err := run(ctx, r.top, nil, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, fmt.Errorf("listing worktrees: %w", err)
	}
	return parseWorktrees(string(out))
}

const zeroSHA = "0000000000000000000000000000000000000000"

// parseWorktrees parses `git worktree list --porcelain -z`: NUL-terminated
// attribute lines, with an empty line ending each record.
func parseWorktrees(out string) ([]Worktree, error) {
	var (
		list []Worktree
		cur  *Worktree
	)
	for _, field := range strings.Split(out, "\x00") {
		if field == "" {
			if cur != nil {
				list = append(list, *cur)
				cur = nil
			}
			continue
		}
		key, value, _ := strings.Cut(field, " ")
		if key == "worktree" {
			if cur != nil {
				list = append(list, *cur)
			}
			p := filepath.Clean(value)
			cur = &Worktree{ID: WorktreeID(p), Path: p}
			continue
		}
		if cur == nil {
			return nil, fmt.Errorf("parsing worktree list: %q before any worktree line", field)
		}
		switch key {
		case "HEAD":
			if value != zeroSHA {
				cur.Head = value
			}
		case "branch":
			cur.Branch = strings.TrimPrefix(value, "refs/heads/")
		case "detached":
			cur.Detached = true
		case "bare":
			cur.Bare = true
		case "locked":
			cur.Locked = true
		case "prunable":
			cur.Prunable = true
		}
	}
	if cur != nil {
		list = append(list, *cur)
	}
	return list, nil
}
