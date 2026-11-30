package lane

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/nahoomg/crosscheck/internal/testutil"
)

func TestRunChecksCommitInLane(t *testing.T) {
	repo, _, m := newManager(t, Options{Check: "test -f feature.txt"})
	ctx := context.Background()
	base := testutil.Git(t, repo.Dir, "rev-parse", "HEAD")
	testutil.WriteFile(t, repo.Dir, "feature.txt", "x\n")
	withFeature := testutil.Commit(t, repo.Dir, "add feature")

	res, err := m.Run(ctx, "1", withFeature)
	if err != nil || !res.Passed {
		t.Fatalf("check on %s: %+v, %v", withFeature, res, err)
	}
	res, err = m.Run(ctx, "1", base)
	if err != nil || res.Passed || res.ExitCode != 1 {
		t.Fatalf("check on base: %+v, %v; want a failure", res, err)
	}
	if head := testutil.Git(t, m.Path("1"), "rev-parse", "HEAD"); head != base {
		t.Fatalf("lane HEAD = %s, want %s", head, base)
	}
	// The agent's worktree is untouched: the lane did all the work.
	if got := testutil.Git(t, repo.Dir, "status", "--porcelain"); got != "" {
		t.Fatalf("main worktree changed: %q", got)
	}
	if _, err := m.Run(ctx, "9", base); err == nil {
		t.Fatal("Run accepted lane 9")
	}
	land, err := m.Run(ctx, LandLane, withFeature)
	if err != nil || !land.Passed {
		t.Fatalf("land lane: %+v, %v", land, err)
	}
}

func TestLaneKeepsIgnoredPaths(t *testing.T) {
	repo, r, m := newManager(t, Options{
		Check: "mkdir -p node_modules build && touch node_modules/kept build/gone untracked.txt",
		Keep:  []string{"node_modules"},
	})
	ctx := context.Background()
	testutil.WriteFile(t, repo.Dir, ".gitignore", "node_modules/\nbuild/\n")
	first := testutil.Commit(t, repo.Dir, "ignore build output")
	if res, err := m.Run(ctx, "1", first); err != nil || !res.Passed {
		t.Fatalf("first check: %+v, %v", res, err)
	}
	testutil.WriteFile(t, repo.Dir, "two.txt", "2\n")
	second := testutil.Commit(t, repo.Dir, "second")

	verify := New(r, Options{
		Check: "test -f node_modules/kept && test ! -e build/gone && test ! -e untracked.txt && test -f two.txt",
		Keep:  []string{"node_modules"},
	})
	if res, err := verify.Run(ctx, "1", second); err != nil || !res.Passed {
		t.Fatalf("after cleaning: %+v, %v (output %q)", res, err, res.Output)
	}
}

func TestAC3_5_InstallOnlyWhenLockfileChanges(t *testing.T) {
	count := filepath.Join(t.TempDir(), "installs")
	repo, _, m := newManager(t, Options{
		Install:   "echo run >> '" + count + "' && mkdir -p node_modules && cp deps.lock node_modules/.installed",
		Check:     "cmp deps.lock node_modules/.installed", // passes only if install ran first for this lockfile
		Lockfiles: []string{"deps.lock"},
		Keep:      []string{"node_modules"},
	})
	ctx := context.Background()
	installs := func() int {
		t.Helper()
		b, err := os.ReadFile(count)
		if errors.Is(err, os.ErrNotExist) {
			return 0
		}
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(b), "run\n")
	}
	run := func(commit string, wantInstalls int) {
		t.Helper()
		res, err := m.Run(ctx, "1", commit)
		if err != nil || !res.Passed {
			t.Fatalf("check: %+v, %v (output %q)", res, err, res.Output)
		}
		if got := installs(); got != wantInstalls {
			t.Fatalf("installs = %d, want %d", got, wantInstalls)
		}
	}
	testutil.WriteFile(t, repo.Dir, ".gitignore", "node_modules/\n")
	testutil.WriteFile(t, repo.Dir, "deps.lock", "v1\n")
	v1 := testutil.Commit(t, repo.Dir, "lockfile v1")
	run(v1, 1)
	testutil.WriteFile(t, repo.Dir, "src.txt", "code\n")
	sameLock := testutil.Commit(t, repo.Dir, "change code only")
	run(sameLock, 1)
	testutil.WriteFile(t, repo.Dir, "deps.lock", "v2\n")
	v2 := testutil.Commit(t, repo.Dir, "lockfile v2")
	run(v2, 2)
	run(v2, 2)
	run(v1, 3) // back to the old lockfile: different from the last install
}

func TestFailedInstallIsReportedAndRetried(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "attempts")
	repo, _, m := newManager(t, Options{
		Install:   "echo try >> '" + marker + "'; echo cannot install; exit 4",
		Check:     "true",
		Lockfiles: []string{"deps.lock"},
	})
	testutil.WriteFile(t, repo.Dir, "deps.lock", "v1\n")
	c := testutil.Commit(t, repo.Dir, "lockfile")
	for i := range 2 {
		res, err := m.Run(context.Background(), "1", c)
		if err != nil || res.Passed || res.ExitCode != 4 || !strings.HasPrefix(res.Output, "install failed: ") || !strings.Contains(res.Output, "cannot install") {
			t.Fatalf("run %d: %+v, %v", i, res, err)
		}
	}
	if b, _ := os.ReadFile(marker); strings.Count(string(b), "try") != 2 {
		t.Fatalf("a failed install wasn't retried: %q", b)
	}
}

func TestRunSerializesUsersOfOneLane(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	repo, _, m := newManager(t, Options{Check: "echo start >> '" + log + "'; sleep 0.3; echo end >> '" + log + "'"})
	head := testutil.Git(t, repo.Dir, "rev-parse", "HEAD")
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if res, err := m.Run(context.Background(), "1", head); err != nil || !res.Passed {
				t.Errorf("check: %+v, %v", res, err)
			}
		})
	}
	wg.Wait()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(string(b)); strings.Join(got, " ") != "start end start end start end" {
		t.Fatalf("checks in one lane overlapped: %v", got)
	}
}
