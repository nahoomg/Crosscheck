package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/lane"
	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

// landRepo has branch feat-a with one committed file, in a clean worktree.
func landRepo(t *testing.T, check string) (*testutil.Repo, string, *Engine) {
	t.Helper()
	repo := testutil.NewRepo(t)
	a := testutil.AddWorktree(t, repo, "feat-a")
	testutil.WriteFile(t, a, "a.txt", "a\n")
	testutil.Commit(t, a, "add a.txt")
	cfg := testConfig()
	cfg.Check = check
	return repo, a, newEngine(t, repo.Dir, cfg)
}

func rev(t *testing.T, dir, ref string) string {
	t.Helper()
	return testutil.Git(t, dir, "rev-parse", ref)
}

func TestAC5_3_LandCreatesMergeCommitAndMovesBase(t *testing.T) {
	repo, a, e := landRepo(t, "test -f a.txt && test -f README.md")
	// With base checked out nowhere, land moves the ref by compare-and-swap.
	testutil.Git(t, repo.Dir, "switch", "-q", "-c", "parking")
	old, tip := rev(t, repo.Dir, "main"), rev(t, a, "HEAD")

	res, err := e.Land(context.Background(), a, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Branch != "feat-a" || res.Base != "main" || res.Commit == "" || res.Already || res.DryRun {
		t.Fatalf("result %+v", res)
	}
	if got := rev(t, repo.Dir, "main"); got != res.Commit {
		t.Fatalf("main at %s, want the merge %s", got, res.Commit)
	}
	if got := testutil.Git(t, repo.Dir, "log", "-1", "--format=%P|%an|%s", res.Commit); got != old+" "+tip+"|Crosscheck Test|Merge branch 'feat-a' (crosscheck land)" {
		t.Fatalf("merge commit %q, want parents (old base, feat-a) by the user's identity", got)
	}
	// The check ran on the merge in the land lane.
	if got := rev(t, filepath.Join(lane.Dir(e.repo), lane.LandLane), "HEAD"); got != res.Commit {
		t.Fatalf("land lane at %s, want %s", got, res.Commit)
	}
	if got := testutil.Git(t, a, "status", "--porcelain"); got != "" {
		t.Fatalf("landing changed feat-a's worktree: %q", got)
	}
}

func TestAC5_6_FastForwardsCheckedOutBase(t *testing.T) {
	repo, _, e := landRepo(t, "true")
	res, err := e.Land(context.Background(), "feat-a", false)
	if err != nil {
		t.Fatal(err)
	}
	if head := rev(t, repo.Dir, "HEAD"); head != res.Commit {
		t.Fatalf("main worktree at %s, want %s", head, res.Commit)
	}
	if _, err := os.Stat(filepath.Join(repo.Dir, "a.txt")); err != nil {
		t.Fatal("the fast-forward didn't update the main worktree's files")
	}
	if got := testutil.Git(t, repo.Dir, "status", "--porcelain"); got != "" {
		t.Fatalf("main worktree not clean: %q", got)
	}
}

// countingRunner passes every check and counts them.
type countingRunner struct {
	mu   sync.Mutex
	runs int
}

func (c *countingRunner) Run(context.Context, string, string) (lane.Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.runs++
	return lane.Result{Passed: true}, nil
}

func TestAC5_6_RefusesDirtyBaseWorktree(t *testing.T) {
	repo, _, e := landRepo(t, "true")
	cr := &countingRunner{}
	e.runner = cr
	testutil.WriteFile(t, repo.Dir, "README.md", "uncommitted edit on main\n")
	old := rev(t, repo.Dir, "main")
	res, err := e.Land(context.Background(), "feat-a", false)
	if !errors.Is(err, ErrDirtyWorktree) || !strings.Contains(err.Error(), "nothing was moved") {
		t.Fatalf("err = %v, want ErrDirtyWorktree", err)
	}
	if !slices.Equal(res.Dirty, []string{" M README.md"}) {
		t.Fatalf("dirty files %q", res.Dirty)
	}
	if rev(t, repo.Dir, "main") != old || cr.runs != 0 {
		t.Fatalf("main moved or a check ran (%d)", cr.runs)
	}
	if got := testutil.Git(t, repo.Dir, "status", "--porcelain"); got != "M README.md" {
		t.Fatalf("main worktree changed: %q", got)
	}
}

func TestAC5_5_RefusesDirtyWorktree(t *testing.T) {
	repo, a, e := landRepo(t, "true")
	testutil.WriteFile(t, a, "a.txt", "changed\n")
	testutil.WriteFile(t, a, "new.txt", "untracked\n")
	old := rev(t, repo.Dir, "main")
	res, err := e.Land(context.Background(), a, false)
	if !errors.Is(err, ErrDirtyWorktree) {
		t.Fatalf("err = %v, want ErrDirtyWorktree", err)
	}
	if !slices.Equal(res.Dirty, []string{" M a.txt", "?? new.txt"}) {
		t.Fatalf("dirty files %q", res.Dirty)
	}
	if rev(t, repo.Dir, "main") != old {
		t.Fatal("main moved")
	}
}

// movingRunner passes every check, but moves base while the first moves
// checks run, as another land would.
type movingRunner struct {
	dir   string
	moves int
	mu    sync.Mutex
	seen  []string // commits checked
}

func (m *movingRunner) Run(ctx context.Context, _ string, commit string) (lane.Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seen = append(m.seen, commit)
	if len(m.seen) <= m.moves {
		tree, err := gitx.Command(ctx, m.dir, nil, "rev-parse", "main^{tree}")
		if err != nil {
			return lane.Result{}, err
		}
		c, err := gitx.Command(ctx, m.dir, nil, "commit-tree", strings.TrimSpace(tree), "-p", "main", "-m", fmt.Sprintf("concurrent %d", len(m.seen)))
		if err != nil {
			return lane.Result{}, err
		}
		if _, err := gitx.Command(ctx, m.dir, nil, "update-ref", "refs/heads/main", strings.TrimSpace(c)); err != nil {
			return lane.Result{}, err
		}
	}
	return lane.Result{Passed: true}, nil
}

func TestAC5_4_RetryOnceThenFail(t *testing.T) {
	for _, tc := range []struct {
		moves   int
		wantErr error
	}{{moves: 1}, {moves: 2, wantErr: ErrBaseMovedTwice}} {
		repo, _, e := landRepo(t, "true")
		testutil.Git(t, repo.Dir, "switch", "-q", "-c", "parking") // base checked out nowhere
		mr := &movingRunner{dir: repo.Dir, moves: tc.moves}
		e.runner = mr
		res, err := e.Land(context.Background(), "feat-a", false)
		if !errors.Is(err, tc.wantErr) {
			t.Fatalf("%d moves: err = %v, want %v", tc.moves, err, tc.wantErr)
		}
		if len(mr.seen) != 2 {
			t.Fatalf("%d moves: %d checks, want one retry", tc.moves, len(mr.seen))
		}
		main := rev(t, repo.Dir, "main")
		if tc.wantErr != nil {
			if got := testutil.Git(t, repo.Dir, "log", "-1", "--format=%s", main); got != "concurrent 2" {
				t.Fatalf("land moved main after failing: %s", got)
			}
			if err.Error() != "base moved twice while landing; run land again" {
				t.Fatalf("message %q", err)
			}
			continue
		}
		// The retry merged onto the moved base.
		if main != res.Commit || rev(t, repo.Dir, res.Commit+"^1") != rev(t, repo.Dir, "main^1") {
			t.Fatalf("main %s, result %+v", main, res)
		}
		if got := testutil.Git(t, repo.Dir, "log", "-1", "--format=%s", res.Commit+"^1"); got != "concurrent 1" {
			t.Fatalf("the retry's first parent is %q, want the moved base", got)
		}
	}
}

func TestAC5_4_RetryWhenCheckedOutBaseMoves(t *testing.T) {
	repo, _, e := landRepo(t, "true")
	cr := &commitOnMainRunner{dir: repo.Dir}
	e.runner = cr
	res, err := e.Land(context.Background(), "feat-a", false)
	if err != nil {
		t.Fatal(err)
	}
	if cr.runs != 2 || rev(t, repo.Dir, "HEAD") != res.Commit {
		t.Fatalf("runs %d, main worktree at %s, result %s", cr.runs, rev(t, repo.Dir, "HEAD"), res.Commit)
	}
}

// commitOnMainRunner commits in the main worktree during the first check.
type commitOnMainRunner struct {
	dir  string
	runs int
}

func (c *commitOnMainRunner) Run(ctx context.Context, _ string, _ string) (lane.Result, error) {
	c.runs++
	if c.runs == 1 {
		if err := os.WriteFile(filepath.Join(c.dir, "main.txt"), []byte("x\n"), 0o600); err != nil {
			return lane.Result{}, err
		}
		for _, args := range [][]string{{"add", "main.txt"}, {"commit", "-q", "-m", "work on main"}} {
			if _, err := gitx.Command(ctx, c.dir, nil, args...); err != nil {
				return lane.Result{}, err
			}
		}
	}
	return lane.Result{Passed: true}, nil
}

func TestAC5_7_NotesFailingCells(t *testing.T) {
	repo, a, e := landRepo(t, "true")
	b := testutil.AddWorktree(t, repo, "feat-b")
	ida, idb := gitx.WorktreeID(a), gitx.WorktreeID(b)
	st := state.State{
		Base:      state.Base{Name: "main"},
		Worktrees: []state.Worktree{{ID: ida, Path: a, Branch: "feat-a"}, {ID: idb, Path: b, Branch: "feat-b"}},
		Cells: []state.Cell{
			{A: ida, B: state.BaseID, Kind: state.KindClean},
			{A: ida, B: idb, Kind: state.KindCheckFail},
			{A: idb, B: state.BaseID, Kind: state.KindCheckFail},
		},
	}
	if err := e.store.Write(st); err != nil {
		t.Fatal(err)
	}
	res, err := e.Land(context.Background(), a, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"note: feat-b fails when merged with feat-a; it will need changes after this lands"}
	if !slices.Equal(res.Notes, want) {
		t.Fatalf("notes %q, want %q", res.Notes, want)
	}
}

// slowRunner records when each check runs.
type slowRunner struct {
	mu        sync.Mutex
	intervals [][2]time.Time
}

func (s *slowRunner) Run(context.Context, string, string) (lane.Result, error) {
	start := time.Now()
	time.Sleep(150 * time.Millisecond)
	s.mu.Lock()
	s.intervals = append(s.intervals, [2]time.Time{start, time.Now()})
	s.mu.Unlock()
	return lane.Result{Passed: true}, nil
}

func TestLandLockSerializesLands(t *testing.T) {
	repo, _, e := landRepo(t, "true")
	b := testutil.AddWorktree(t, repo, "feat-b")
	testutil.WriteFile(t, b, "b.txt", "b\n")
	testutil.Commit(t, b, "add b.txt")
	sr := &slowRunner{}
	e.runner = sr
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, branch := range []string{"feat-a", "feat-b"} {
		wg.Go(func() {
			_, err := e.Land(context.Background(), branch, false)
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(sr.intervals) != 2 {
		t.Fatalf("%d checks, want 2", len(sr.intervals))
	}
	first, second := sr.intervals[0], sr.intervals[1]
	if second[0].Before(first[1]) {
		t.Fatalf("lands overlapped: %v and %v", first, second)
	}
	files := testutil.Git(t, repo.Dir, "ls-tree", "--name-only", "main")
	if !strings.Contains(files, "a.txt") || !strings.Contains(files, "b.txt") {
		t.Fatalf("main has %q, want both branches", files)
	}
}

func TestLandDryRunAndAlreadyLanded(t *testing.T) {
	repo, _, e := landRepo(t, "true")
	old := rev(t, repo.Dir, "main")
	res, err := e.Land(context.Background(), "feat-a", true)
	if err != nil || !res.DryRun || res.Commit == "" {
		t.Fatalf("dry run: %+v, %v", res, err)
	}
	if rev(t, repo.Dir, "main") != old {
		t.Fatal("a dry run moved main")
	}
	if _, err := e.Land(context.Background(), "feat-a", false); err != nil {
		t.Fatal(err)
	}
	again, err := e.Land(context.Background(), "feat-a", false)
	if err != nil || !again.Already {
		t.Fatalf("landing twice: %+v, %v", again, err)
	}
}

func TestLandFailsWhenTheCheckFails(t *testing.T) {
	repo, _, e := landRepo(t, "echo 'merged code is broken'; exit 3")
	old := rev(t, repo.Dir, "main")
	res, err := e.Land(context.Background(), "feat-a", false)
	if !errors.Is(err, ErrCheckFailed) {
		t.Fatalf("err = %v, want ErrCheckFailed", err)
	}
	if !strings.HasPrefix(res.Check, "echo 'merged code is broken'; exit 3 exited 3\n") || !strings.Contains(res.Check, "merged code is broken") {
		t.Fatalf("check %q", res.Check)
	}
	if rev(t, repo.Dir, "main") != old {
		t.Fatal("main moved after a failing check")
	}
}

func TestLandResolvesTargets(t *testing.T) {
	repo, a, e := landRepo(t, "true")
	ctx := context.Background()
	if err := os.MkdirAll(filepath.Join(a, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if res, err := e.Land(ctx, filepath.Join(a, "sub"), true); err != nil || res.Branch != "feat-a" {
		t.Fatalf("a path inside the worktree: %+v, %v", res, err)
	}
	testutil.Git(t, repo.Dir, "branch", "loose", "feat-a")
	if res, err := e.Land(ctx, "loose", true); err != nil || res.Branch != "loose" {
		t.Fatalf("a branch without a worktree: %+v, %v", res, err)
	}
	for target, want := range map[string]string{
		"no-such-branch": `no branch or worktree named "no-such-branch"`,
		"main":           "is the base branch",
		t.TempDir():      "isn't a worktree of this repository",
	} {
		if _, err := e.Land(ctx, target, true); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Land(%q) = %v, want an error containing %q", target, err, want)
		}
	}
	spike := filepath.Join(repo.Root, "spike")
	testutil.Git(t, repo.Dir, "worktree", "add", "-q", "--detach", spike)
	if _, err := e.Land(ctx, spike, true); err == nil || !strings.Contains(err.Error(), "detached HEAD") {
		t.Fatalf("detached worktree: %v", err)
	}
}

func TestLandConflictIsReported(t *testing.T) {
	repo, a, e := landRepo(t, "true")
	testutil.WriteFile(t, a, "README.md", "feat-a's README\n")
	testutil.Commit(t, a, "edit README")
	testutil.WriteFile(t, repo.Dir, "README.md", "main's README\n")
	testutil.Commit(t, repo.Dir, "edit README on main")
	if _, err := e.Land(context.Background(), "feat-a", false); err == nil || !strings.Contains(err.Error(), "conflicts in: README.md") {
		t.Fatalf("err = %v, want a conflict naming README.md", err)
	}
}
