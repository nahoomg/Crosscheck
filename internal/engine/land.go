package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/lane"
	"github.com/nahoomg/crosscheck/internal/state"
)

// Landing errors (SPEC §7).
var (
	// ErrDirtyWorktree means a worktree that must be clean has uncommitted
	// changes.
	ErrDirtyWorktree = errors.New("worktree has uncommitted changes")
	// ErrBaseMovedTwice means base moved during both attempts to land.
	ErrBaseMovedTwice = errors.New("base moved twice while landing; run land again")
	// ErrCheckFailed means the check failed on the merge being landed.
	ErrCheckFailed = errors.New("the check fails on the merge")
)

// LandResult describes a land, or why it didn't happen.
type LandResult struct {
	Branch  string   // the branch being landed
	Base    string   // the base branch
	Commit  string   // the merge commit: the new base tip, or the would-be one with DryRun
	Notes   []string // "note:" lines about agents that will need changes (AC5.7)
	DryRun  bool
	Already bool     // the branch was already in base, so nothing changed
	Dirty   []string // with ErrDirtyWorktree, the changed paths
	Check   string   // with ErrCheckFailed, the check's summary and output
}

// landTarget is the branch being landed and its worktree, if it has one.
type landTarget struct {
	branch string
	wt     *gitx.Worktree
}

// Land merges a finished branch into base only after the merge passes the
// check, then moves base with a compare-and-swap (SPEC §6.8). target is a
// worktree path or a branch name.
func (e *Engine) Land(ctx context.Context, target string, dryRun bool) (LandResult, error) {
	res := LandResult{Base: e.cfg.Base, DryRun: dryRun}
	release, err := lockWait(ctx, filepath.Join(e.repo.StateDir(), "land.lock"))
	if err != nil {
		return res, err
	}
	defer release()

	t, err := e.resolveTarget(ctx, target)
	if err != nil {
		return res, err
	}
	res.Branch = t.branch
	if t.wt != nil {
		if dirty, err := e.dirtyFiles(ctx, t.wt.Path); err != nil {
			return res, err
		} else if len(dirty) > 0 {
			res.Dirty = dirty
			return res, fmt.Errorf("%s (%s): %w", t.branch, t.wt.Path, ErrDirtyWorktree)
		}
	}
	res.Notes = e.landNotes(t)

	// One retry when base moves during the check (AC5.4).
	for range 2 {
		done, err := e.landOnce(ctx, t, &res)
		if err != nil || done {
			return res, err
		}
	}
	return res, ErrBaseMovedTwice
}

// landOnce merges and checks against the current base tip, then moves base.
// done is true once landed, already in base, or checked for a dry run; it's
// false with no error when base moved meanwhile, so the caller retries.
func (e *Engine) landOnce(ctx context.Context, t landTarget, res *LandResult) (done bool, err error) {
	baseRef := "refs/heads/" + e.cfg.Base
	old, err := e.repo.RevParse(ctx, baseRef)
	if err != nil {
		return false, err
	}
	// Refuse a dirty base worktree before spending a check on it (AC5.6).
	baseWT, err := e.baseWorktree(ctx)
	if err != nil {
		return false, err
	}
	if baseWT != nil {
		if dirty, err := e.dirtyFiles(ctx, baseWT.Path); err != nil {
			return false, err
		} else if len(dirty) > 0 {
			res.Dirty = dirty
			return false, fmt.Errorf("%s is checked out in %s: %w; nothing was moved", e.cfg.Base, baseWT.Path, ErrDirtyWorktree)
		}
	}
	tip, err := e.repo.RevParse(ctx, "refs/heads/"+t.branch)
	if err != nil {
		return false, err
	}
	if in, err := e.repo.IsAncestor(ctx, tip, old); err != nil {
		return false, err
	} else if in {
		res.Already, res.Commit = true, old
		return true, nil
	}

	merged, err := e.repo.MergeTree(ctx, old, tip)
	if err != nil {
		return false, err
	}
	if !merged.Clean {
		return false, fmt.Errorf("merging %s into %s conflicts in: %s", t.branch, e.cfg.Base, strings.Join(merged.Conflicts, ", "))
	}
	msg := fmt.Sprintf("Merge branch '%s' (crosscheck land)", t.branch)
	commit, err := e.repo.MergeCommit(ctx, merged.Tree, []string{old, tip}, msg)
	if err != nil {
		return false, err
	}
	// The land lane checks the merge out and runs the check there.
	r, err := e.runner.Run(ctx, lane.LandLane, commit)
	if err != nil {
		return false, fmt.Errorf("checking the merge of %s into %s: %w", t.branch, e.cfg.Base, err)
	}
	if !r.Passed {
		res.Check = fmt.Sprintf("%s exited %d", state.Truncate(e.cfg.Check, 60), r.ExitCode)
		if out := strings.TrimSpace(state.Tail(state.Sanitize(r.Output), state.MaxOutputTail)); out != "" {
			res.Check += "\n" + out
		}
		return false, fmt.Errorf("%s merged into %s: %w", t.branch, e.cfg.Base, ErrCheckFailed)
	}
	res.Commit = commit
	if res.DryRun {
		return true, nil
	}

	// Move base: a compare-and-swap of the ref, or a fast-forward of the
	// worktree that has base checked out, which mustn't have gained changes.
	baseWT, err = e.baseWorktree(ctx)
	if err != nil {
		return false, err
	}
	if baseWT == nil {
		err := e.repo.UpdateRefCAS(ctx, baseRef, commit, old)
		if errors.Is(err, gitx.ErrRefMoved) {
			res.Commit = ""
			return false, nil
		}
		return err == nil, err
	}
	if dirty, err := e.dirtyFiles(ctx, baseWT.Path); err != nil {
		return false, err
	} else if len(dirty) > 0 {
		res.Dirty, res.Commit = dirty, ""
		return false, fmt.Errorf("%s is checked out in %s: %w; nothing was moved", e.cfg.Base, baseWT.Path, ErrDirtyWorktree)
	}
	if baseWT.Head != old {
		res.Commit = ""
		return false, nil
	}
	err = e.repo.FastForward(ctx, baseWT.Path, commit)
	if errors.Is(err, gitx.ErrNotFastForward) {
		res.Commit = ""
		return false, nil
	}
	return err == nil, err
}

// resolveTarget finds the branch to land from a worktree path or a branch
// name. A branch without a worktree has nothing uncommitted.
func (e *Engine) resolveTarget(ctx context.Context, target string) (landTarget, error) {
	wts, err := e.repo.Worktrees(ctx)
	if err != nil {
		return landTarget{}, err
	}
	var t landTarget
	if abs, err := filepath.Abs(target); err == nil && isDir(abs) {
		for i := range wts {
			w := wts[i]
			if (abs == w.Path || strings.HasPrefix(abs, w.Path+string(os.PathSeparator))) && (t.wt == nil || len(w.Path) > len(t.wt.Path)) {
				t.wt = &w
			}
		}
		if t.wt == nil {
			return t, fmt.Errorf("%s isn't a worktree of this repository", target)
		}
		if t.wt.Branch == "" {
			return t, fmt.Errorf("the worktree at %s has a detached HEAD, so there's no branch to land", t.wt.Path)
		}
		t.branch = t.wt.Branch
	} else {
		if _, err := e.repo.RevParse(ctx, "refs/heads/"+target); err != nil {
			return t, fmt.Errorf("no branch or worktree named %q", target)
		}
		t.branch = target
		for i := range wts {
			if wts[i].Branch == target {
				w := wts[i]
				t.wt = &w
			}
		}
	}
	if t.branch == e.cfg.Base {
		return t, fmt.Errorf("%s is the base branch; land a branch into it instead", t.branch)
	}
	return t, nil
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// baseWorktree returns the worktree with base checked out, or nil.
func (e *Engine) baseWorktree(ctx context.Context) (*gitx.Worktree, error) {
	wts, err := e.repo.Worktrees(ctx)
	if err != nil {
		return nil, err
	}
	for i := range wts {
		if wts[i].Branch == e.cfg.Base && !wts[i].Bare {
			return &wts[i], nil
		}
	}
	return nil, nil
}

// dirtyFiles lists a worktree's uncommitted changes as "XY path".
func (e *Engine) dirtyFiles(ctx context.Context, dir string) ([]string, error) {
	entries, err := e.repo.Status(ctx, dir)
	if err != nil {
		return nil, err
	}
	files := make([]string, len(entries))
	for i, en := range entries {
		files[i] = strings.ReplaceAll(en.XY, ".", " ") + " " + en.Path
	}
	return files, nil
}

// landNotes names the agents that fail when merged with the target (AC5.7):
// they will need changes once it lands.
func (e *Engine) landNotes(t landTarget) []string {
	st, err := e.store.Read()
	if err != nil {
		return nil
	}
	var id string
	for _, w := range st.Worktrees {
		if (t.wt != nil && w.Path == t.wt.Path) || (t.wt == nil && w.Branch == t.branch) {
			id = w.ID
		}
	}
	if id == "" {
		return nil
	}
	var notes []string
	for _, c := range st.CellsFor(id) {
		if c.Kind == state.KindCheckFail && !c.IsBase() {
			notes = append(notes, fmt.Sprintf("note: %s fails when merged with %s; it will need changes after this lands",
				st.Label(c.Other(id)), t.branch))
		}
	}
	return notes
}

// lockWait takes an exclusive lock on path, waiting while another process
// holds it.
func lockWait(ctx context.Context, path string) (func(), error) {
	for {
		release, err := tryLock(path)
		if !errors.Is(err, errLocked) {
			return release, err
		}
		t := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, fmt.Errorf("waiting for another land to finish: %w", ctx.Err())
		case <-t.C:
		}
	}
}
