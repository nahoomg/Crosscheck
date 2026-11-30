// Package gitx runs git. It is the only package that starts git processes,
// and every process gets an environment that never takes optional locks.
package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// maxStderr bounds how much of git's stderr an Error keeps.
const maxStderr = 2048

// Error is a git command that failed.
type Error struct {
	Args     []string // git's arguments, without the binary name
	ExitCode int      // -1 when git didn't start or was killed
	Stderr   string   // trimmed
	Err      error    // the error from os/exec
}

func (e *Error) Error() string {
	msg := e.Stderr
	if msg == "" {
		msg = e.Err.Error()
	}
	return fmt.Sprintf("git %s: %s", subcommand(e.Args), msg)
}

func (e *Error) Unwrap() error { return e.Err }

func subcommand(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// exitCode returns git's exit code when err is an *Error, or -1.
func exitCode(err error) int {
	var ge *Error
	if errors.As(err, &ge) {
		return ge.ExitCode
	}
	return -1
}

// inheritedGitVars select a repository or index. Inherited values would make
// git act on the wrong one, so they are removed from the environment.
var inheritedGitVars = []string{"GIT_DIR=", "GIT_WORK_TREE=", "GIT_INDEX_FILE=", "GIT_COMMON_DIR=", "GIT_PREFIX="}

// environ builds a git process environment: the inherited one without the
// repository-selecting variables, then the safe settings, then extra. Later
// entries win, so extra can set GIT_INDEX_FILE.
func environ(extra []string) []string {
	env := make([]string, 0, len(os.Environ())+3+len(extra))
	for _, kv := range os.Environ() {
		if !hasAnyPrefix(kv, inheritedGitVars) {
			env = append(env, kv)
		}
	}
	// GIT_OPTIONAL_LOCKS=0 stops read commands such as status from taking the
	// index lock, which would break an agent's concurrent git add.
	env = append(env, "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
	return append(env, extra...)
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// run runs git with args in dir and returns its stdout. A non-zero exit
// returns an *Error, which callers inspect when an exit code has meaning.
func run(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = environ(env)
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.Bytes(), nil
	}
	ge := &Error{Args: args, ExitCode: -1, Stderr: trimStderr(stderr.String()), Err: err}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		ge.ExitCode = ee.ExitCode()
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		ge.Err = ctxErr
	}
	return stdout.Bytes(), ge
}

func trimStderr(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > maxStderr {
		s = "…" + s[len(s)-maxStderr:]
	}
	return s
}

// Command runs git with args in dir, adding env to the safe environment, and
// returns its stdout. Tests and the demo use it to build repositories.
func Command(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	out, err := run(ctx, dir, env, args...)
	return string(out), err
}

// line runs git and returns its stdout without the trailing newline.
func line(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	out, err := run(ctx, dir, env, args...)
	return strings.TrimRight(string(out), "\n"), err
}
