package gitx

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Sentinel errors.
var (
	// ErrGitTooOld means git is missing or older than 2.38, which added
	// merge-tree --write-tree.
	ErrGitTooOld = errors.New("crosscheck needs git 2.38 or later")
	// ErrNotARepo means the directory isn't inside a git repository.
	ErrNotARepo = errors.New("not inside a git repository")
)

// minMajor and minMinor are the oldest supported git version.
const minMajor, minMinor = 2, 38

// Repo is a repository located from one of its worktrees.
type Repo struct {
	top       string // top-level directory of the worktree Open was given
	commonDir string // absolute git common directory
}

// Open checks that git is recent enough and locates the repository that
// contains dir.
func Open(ctx context.Context, dir string) (*Repo, error) {
	if err := checkVersion(ctx); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolving %s: %w", dir, err)
	}
	out, err := line(ctx, abs, nil, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir")
	if err != nil {
		var ge *Error
		if errors.As(err, &ge) && strings.Contains(ge.Stderr, "not a git repository") {
			return nil, fmt.Errorf("%s: %w", abs, ErrNotARepo)
		}
		return nil, fmt.Errorf("locating the repository: %w", err)
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 2 {
		return nil, fmt.Errorf("locating the repository: unexpected rev-parse output %q", out)
	}
	return &Repo{top: filepath.Clean(lines[0]), commonDir: filepath.Clean(lines[1])}, nil
}

// TopLevel is the top-level directory of the worktree the repo was opened from.
func (r *Repo) TopLevel() string { return r.top }

// CommonDir is the absolute git directory shared by all worktrees.
func (r *Repo) CommonDir() string { return r.commonDir }

// StateDir is where Crosscheck keeps its files: <git-common-dir>/crosscheck.
func (r *Repo) StateDir() string { return filepath.Join(r.commonDir, "crosscheck") }

var versionRE = regexp.MustCompile(`(\d+)\.(\d+)(?:\.(\d+))?`)

// checkVersion returns an error wrapping ErrGitTooOld when git is missing or
// older than 2.38.
func checkVersion(ctx context.Context) error {
	out, err := line(ctx, "", nil, "version")
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return fmt.Errorf("%w (git was not found on PATH)", ErrGitTooOld)
		}
		return fmt.Errorf("running git version: %w", err)
	}
	major, minor, version, ok := parseVersion(out)
	if !ok {
		return fmt.Errorf("parsing git version %q: unrecognised format", out)
	}
	if major < minMajor || (major == minMajor && minor < minMinor) {
		return fmt.Errorf("%w (found %s)", ErrGitTooOld, version)
	}
	return nil
}

// parseVersion extracts the version from `git version` output such as
// "git version 2.39.3 (Apple Git-146)".
func parseVersion(s string) (major, minor int, version string, ok bool) {
	m := versionRE.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, "", false
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return 0, 0, "", false
	}
	return major, minor, m[0], true
}
