package lane

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	// maxOutput is how much output a Result keeps: the last 64 KiB.
	maxOutput = 64 << 10
	// killGrace is the time between SIGTERM and SIGKILL for a stopped check.
	killGrace = 2 * time.Second
)

// ErrTimeout wraps the error for a check or install that ran too long.
var ErrTimeout = errors.New("timed out")

// Result is the outcome of one check run.
type Result struct {
	Passed   bool
	ExitCode int    // 128+N when killed by signal N
	Output   string // the last 64 KiB of combined stdout and stderr, ANSI stripped
	Duration time.Duration
	TimedOut bool
}

// Runner runs the check on a commit in a lane. Lane is "1" to "8" or "land".
// A failing check returns Passed false and a nil error; an error means the
// check didn't finish: it couldn't start, was cancelled, or timed out
// (ErrTimeout).
type Runner interface {
	Run(ctx context.Context, lane string, commit string) (Result, error)
}

// shell runs command with sh -c in dir, in a new process group. When ctx
// ends or timeout passes, the whole group gets SIGTERM, then SIGKILL after
// killGrace. A timeout of zero or less means no deadline. what names the
// command in a timeout error.
func shell(ctx context.Context, dir, lane, what, command string, timeout time.Duration) (Result, error) {
	tctx, cancel := context.WithCancel(ctx)
	if timeout > 0 {
		tctx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()

	out := newTail(maxOutput)
	cmd := exec.CommandContext(tctx, "sh", "-c", command)
	cmd.Dir = dir
	cmd.Env = checkEnv(lane)
	cmd.Stdout, cmd.Stderr = out, out // one pipe, so output stays in order
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	var (
		mu     sync.Mutex
		killer *time.Timer
	)
	cmd.Cancel = func() error {
		pgid := cmd.Process.Pid
		mu.Lock()
		killer = time.AfterFunc(killGrace, func() { _ = syscall.Kill(-pgid, syscall.SIGKILL) })
		mu.Unlock()
		return syscall.Kill(-pgid, syscall.SIGTERM)
	}
	// A child that keeps the output pipe open can't hang Wait for longer.
	cmd.WaitDelay = killGrace + time.Second

	start := time.Now()
	err := cmd.Run()
	res := Result{Duration: time.Since(start), Output: StripANSI(out.String())}
	if cmd.Process != nil {
		// Nothing the check started may outlive it.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	mu.Lock()
	if killer != nil {
		killer.Stop()
	}
	mu.Unlock()

	switch {
	case ctx.Err() != nil:
		return res, fmt.Errorf("%s stopped: %w", what, ctx.Err())
	case errors.Is(tctx.Err(), context.DeadlineExceeded):
		res.TimedOut, res.ExitCode = true, -1
		return res, fmt.Errorf("%s %w after %s", what, ErrTimeout, timeout)
	case err == nil, errors.Is(err, exec.ErrWaitDelay):
		// ErrWaitDelay: the command succeeded, but a child held its output open.
		res.Passed = true
		return res, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		res.ExitCode = exitStatus(ee)
		return res, nil
	}
	return res, fmt.Errorf("running %s: %w", what, err)
}

func exitStatus(ee *exec.ExitError) int {
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return ee.ExitCode()
}

// checkEnv is the environment checks run with: the inherited one without
// variables that would point git at another repository, plus the variables
// SPEC §6.5 sets.
func checkEnv(lane string) []string {
	var env []string
	for _, kv := range os.Environ() {
		switch k, _, _ := strings.Cut(kv, "="); k {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX":
			continue
		}
		env = append(env, kv)
	}
	return append(env, "CROSSCHECK=1", "CROSSCHECK_LANE="+lane, "CI=1")
}

// tail keeps the last limit bytes written to it.
type tail struct {
	mu    sync.Mutex
	limit int
	buf   []byte
}

func newTail(limit int) *tail { return &tail{limit: limit} }

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 2*t.limit {
		n := copy(t.buf, t.buf[len(t.buf)-t.limit:])
		t.buf = t.buf[:n]
	}
	return len(p), nil
}

// String returns the kept bytes, starting at a character boundary.
func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.buf
	if len(b) > t.limit {
		b = b[len(b)-t.limit:]
	}
	for len(b) > 0 && !utf8.RuneStart(b[0]) {
		b = b[1:]
	}
	return string(b)
}

// ansiRE matches CSI sequences (colours, cursor movement), OSC sequences
// (titles, hyperlinks) and two-character escapes.
var ansiRE = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)?|\x1b[@-Z\\-_]`)

// StripANSI removes ANSI escape sequences from s.
func StripANSI(s string) string { return ansiRE.ReplaceAllString(s, "") }
