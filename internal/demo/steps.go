// Package demo plays the agents of the scripted scenario in SPEC §12 inside a
// throwaway repository, and directs the crosscheck demo tour. It's the only
// code that writes to worktrees, and only to the ones it creates.
package demo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nahoomg/crosscheck/internal/gitx"
)

// ErrUnknownStep means a step name isn't one of StepList.
var ErrUnknownStep = errors.New("unknown demo step")

// StepList names the scripted steps in the order they run.
func StepList() string { return "setup, rename, use-old, commit-a, fix-b" }

// Step runs the named step against the demo directory dir.
func Step(ctx context.Context, name, dir string) error {
	switch name {
	case "setup":
		return Setup(ctx, dir)
	case "rename":
		return Rename(ctx, dir)
	case "use-old":
		return UseOld(ctx, dir)
	case "commit-a":
		return CommitA(ctx, dir)
	case "fix-b":
		return FixB(ctx, dir)
	}
	return fmt.Errorf("%w %q; the steps are %s", ErrUnknownStep, name, StepList())
}

// The demo project (SPEC §12.1).
const (
	userSh = `user_email() {
  printf '%s\n' "ada@example.com"
}
`
	welcomeSh = `#!/bin/sh
set -eu
. "$(dirname "$0")/../lib/user.sh"
email="$(user_email)"
printf 'Welcome, %s\n' "$email"
`
	checkSh = `#!/bin/sh
# Runs every script in bin/ and stops at the first failure.
set -eu
for f in bin/*.sh; do
  sh "$f" >/dev/null
done
echo "all scripts ran"
`
	configToml = `base = "main"
check = "sh check.sh"
debounce = "1s"
poll = "250ms"
`
	invoiceSh = `#!/bin/sh
set -eu
. "$(dirname "$0")/../lib/user.sh"
email="$(user_email)"
printf 'Invoice sent to %s\n' "$email"
`
	renamedUserSh = `user_primary_email() {
  printf '%s\n' "ada@example.com"
}
`
	newCall = `email="$(user_primary_email)"`
)

// Paths of the demo's worktrees inside dir.
func mainDir(dir string) string { return filepath.Join(dir, "main") }
func featA(dir string) string   { return filepath.Join(dir, "feat-a") }
func featB(dir string) string   { return filepath.Join(dir, "feat-b") }

// Setup creates DIR/main, a repository on branch main with the demo project
// committed, and the linked worktrees DIR/feat-a and DIR/feat-b on new
// branches feat-a and feat-b.
func Setup(ctx context.Context, dir string) error {
	repo := mainDir(dir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	if err := os.Mkdir(repo, 0o750); err != nil {
		return fmt.Errorf("creating the demo repository: %w", err)
	}
	steps := [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "Crosscheck Demo"},
		{"config", "user.email", "demo@crosscheck.invalid"},
		// Keep a developer's global signing and hook settings out of the demo.
		{"config", "commit.gpgSign", "false"},
		{"config", "core.hooksPath", filepath.Join(repo, ".git", "no-hooks")},
	}
	for _, args := range steps {
		if err := git(ctx, repo, args...); err != nil {
			return err
		}
	}
	for name, content := range map[string]string{
		"lib/user.sh":      userSh,
		"bin/welcome.sh":   welcomeSh,
		"check.sh":         checkSh,
		".crosscheck.toml": configToml,
	} {
		if err := writeFile(repo, name, content); err != nil {
			return err
		}
	}
	for _, args := range [][]string{
		{"add", "-A"},
		{"commit", "-q", "-m", "Add the demo project"},
		{"worktree", "add", "-q", "-b", "feat-a", featA(dir)},
		{"worktree", "add", "-q", "-b", "feat-b", featB(dir)},
	} {
		if err := git(ctx, repo, args...); err != nil {
			return err
		}
	}
	return nil
}

// Rename plays agent A: it renames user_email to user_primary_email and
// updates its caller, leaving the change uncommitted.
func Rename(_ context.Context, dir string) error {
	if err := writeFile(featA(dir), "lib/user.sh", renamedUserSh); err != nil {
		return err
	}
	return replaceLine(featA(dir), "bin/welcome.sh", 4, newCall)
}

// UseOld plays agent B: it adds bin/invoice.sh, which still calls the old
// name, leaving it uncommitted.
func UseOld(_ context.Context, dir string) error {
	return writeFile(featB(dir), "bin/invoice.sh", invoiceSh)
}

// CommitA commits agent A's rename.
func CommitA(ctx context.Context, dir string) error {
	if err := git(ctx, featA(dir), "add", "-A"); err != nil {
		return err
	}
	return git(ctx, featA(dir), "commit", "-q", "-m", "Rename user_email to user_primary_email")
}

// FixB plays agent B adapting after A lands: it commits the invoice script,
// rebases onto main and switches to the new name.
func FixB(ctx context.Context, dir string) error {
	wt := featB(dir)
	for _, args := range [][]string{
		{"add", "bin/invoice.sh"},
		{"commit", "-q", "-m", "Add invoice script"},
		{"rebase", "-q", "main"},
	} {
		if err := git(ctx, wt, args...); err != nil {
			return err
		}
	}
	if err := replaceLine(wt, "bin/invoice.sh", 4, newCall); err != nil {
		return err
	}
	if err := git(ctx, wt, "add", "bin/invoice.sh"); err != nil {
		return err
	}
	return git(ctx, wt, "commit", "-q", "-m", "Use user_primary_email")
}

func git(ctx context.Context, dir string, args ...string) error {
	if _, err := gitx.Command(ctx, dir, nil, args...); err != nil {
		return fmt.Errorf("demo: %w", err)
	}
	return nil
}

func writeFile(dir, name, content string) error {
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return fmt.Errorf("creating %s: %w", filepath.Dir(p), err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil { //nolint:gosec // G703: only inside the demo directory the user named
		return fmt.Errorf("writing %s: %w", p, err)
	}
	return nil
}

// replaceLine replaces line n (1-based) of dir/name with text.
func replaceLine(dir, name string, n int, text string) error {
	p := filepath.Join(dir, name)
	data, err := os.ReadFile(p)
	if err != nil {
		return fmt.Errorf("reading %s: %w", p, err)
	}
	lines := strings.Split(string(data), "\n")
	if n < 1 || n > len(lines) {
		return fmt.Errorf("%s has no line %d", p, n)
	}
	lines[n-1] = text
	return writeFile(dir, name, strings.Join(lines, "\n"))
}
