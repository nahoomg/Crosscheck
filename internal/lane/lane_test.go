package lane

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

func TestMain(m *testing.M) { testutil.Main(m) }

func newManager(t *testing.T, opts Options) (*testutil.Repo, *gitx.Repo, *Manager) {
	t.Helper()
	repo := testutil.NewRepo(t)
	r, err := gitx.Open(context.Background(), repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Timeout == 0 {
		opts.Timeout = time.Minute
	}
	return repo, r, New(r, opts)
}

// laneEntries returns the lane worktrees git knows about, keyed by path.
func laneEntries(t *testing.T, r *gitx.Repo, m *Manager) map[string]gitx.Worktree {
	t.Helper()
	wts, err := r.Worktrees(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	lanes := map[string]gitx.Worktree{}
	for _, w := range wts {
		if strings.HasPrefix(w.Path, m.Dir()+string(os.PathSeparator)) {
			lanes[w.Path] = w
		}
	}
	return lanes
}

func TestEnsureCreatesReusesAndRemovesLanes(t *testing.T) {
	repo, r, m := newManager(t, Options{Check: "true"})
	ctx := context.Background()
	if m.Dir() != filepath.Join(repo.Dir, ".git", "crosscheck", "lanes") {
		t.Fatalf("Dir = %s", m.Dir())
	}
	if err := m.Ensure(ctx, 2); err != nil {
		t.Fatal(err)
	}
	lanes := laneEntries(t, r, m)
	if len(lanes) != 2 {
		t.Fatalf("lanes = %+v", lanes)
	}
	for _, name := range []string{"1", "2"} {
		w, ok := lanes[m.Path(name)]
		if !ok || !w.Locked || !w.Detached {
			t.Fatalf("lane %s = %+v, want a locked, detached worktree", name, w)
		}
	}
	reason := testutil.Git(t, repo.Dir, "worktree", "list", "--porcelain")
	if !strings.Contains(reason, "locked crosscheck lane") {
		t.Fatalf("lock reason missing:\n%s", reason)
	}

	// A second Ensure reuses the lanes: a marker file survives.
	marker := filepath.Join(m.Path("1"), "marker")
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.Ensure(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("Ensure recreated an existing lane")
	}

	if err := m.Ensure(ctx, 1); err != nil {
		t.Fatal(err)
	}
	lanes = laneEntries(t, r, m)
	if _, ok := lanes[m.Path("2")]; ok || len(lanes) != 1 {
		t.Fatalf("lane 2 survived Ensure(1): %+v", lanes)
	}
	if _, err := os.Stat(m.Path("2")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("lane 2's directory survived")
	}
}

func TestEnsureRepairsBrokenLanes(t *testing.T) {
	_, r, m := newManager(t, Options{Check: "true"})
	ctx := context.Background()
	if err := m.Ensure(ctx, 1); err != nil {
		t.Fatal(err)
	}
	// Delete the directory behind git's back; the entry is still locked.
	if err := os.RemoveAll(m.Path("1")); err != nil {
		t.Fatal(err)
	}
	// And leave a stray directory where lane 2 will go.
	if err := os.MkdirAll(filepath.Join(m.Path("2"), "junk"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := m.Ensure(ctx, 2); err != nil {
		t.Fatal(err)
	}
	lanes := laneEntries(t, r, m)
	for _, name := range []string{"1", "2"} {
		if w, ok := lanes[m.Path(name)]; !ok || w.Prunable || !w.Locked {
			t.Fatalf("lane %s not repaired: %+v", name, lanes)
		}
	}
	if _, err := os.Stat(filepath.Join(m.Path("2"), "junk")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stray directory content survived")
	}
}

func TestLaneLockExcludesSecondUser(t *testing.T) {
	_, r, m := newManager(t, Options{Check: "true"})
	other := New(r, Options{Check: "true"}) // a second process would open its own file
	release, err := m.Acquire(context.Background(), "1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.TryAcquire("1"); !errors.Is(err, ErrBusy) {
		t.Fatalf("second TryAcquire: err = %v, want ErrBusy", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := other.Acquire(ctx, "1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second Acquire: err = %v, want a deadline error", err)
	}
	if rel2, err := other.TryAcquire("2"); err != nil {
		t.Fatalf("a different lane was blocked: %v", err)
	} else {
		rel2()
	}
	release()
	rel, err := other.TryAcquire("1")
	if err != nil {
		t.Fatalf("lock not released: %v", err)
	}
	rel()
	if _, err := m.TryAcquire("../escape"); err == nil {
		t.Fatal("invalid lane name accepted")
	}
}
