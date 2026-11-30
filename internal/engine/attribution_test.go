package engine

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/lane"
	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

// ruleRunner decides each check from the agents whose marker file
// (agent-<name>.txt) the checked commit contains, so attribution runs
// against real merges with scripted failures.
type ruleRunner struct {
	dir   string
	fails func(in func(string) bool) bool
	mu    sync.Mutex
	runs  [][]string // members of each checked commit, in run order
}

func (r *ruleRunner) Run(ctx context.Context, _ string, commit string) (lane.Result, error) {
	out, err := gitx.Command(ctx, r.dir, nil, "ls-tree", "--name-only", commit)
	if err != nil {
		return lane.Result{}, err
	}
	var members []string
	for _, f := range strings.Fields(out) {
		if name, ok := strings.CutPrefix(f, "agent-"); ok {
			members = append(members, strings.TrimSuffix(name, ".txt"))
		}
	}
	r.mu.Lock()
	r.runs = append(r.runs, members)
	r.mu.Unlock()
	if r.fails(func(name string) bool { return slices.Contains(members, name) }) {
		return lane.Result{ExitCode: 1, Output: "broken with " + strings.Join(members, "+") + "\n"}, nil
	}
	return lane.Result{Passed: true, Output: "ok\n"}, nil
}

func TestAC3_6_AttributionFindsSinglePair(t *testing.T) {
	type want map[string]string // "a×b" → kind, or kind + ": " + summary for unknown
	tests := []struct {
		name   string
		agents []string
		budget int
		fails  func(in func(string) bool) bool
		want   want
	}{
		{
			name: "3 agents, one failing pair", agents: []string{"a", "b", "c"}, budget: 10,
			fails: func(in func(string) bool) bool { return in("a") && in("b") },
			want:  want{"a×b": "check_fail", "a×c": "clean", "b×c": "clean"},
		},
		{
			name: "4 agents, one failing pair", agents: []string{"a", "b", "c", "d"}, budget: 10,
			fails: func(in func(string) bool) bool { return in("b") && in("d") },
			want:  want{"b×d": "check_fail", "a×b": "clean", "a×c": "clean", "a×d": "clean", "b×c": "clean", "c×d": "clean"},
		},
		{
			name: "4 agents, two failing pairs", agents: []string{"a", "b", "c", "d"}, budget: 20,
			fails: func(in func(string) bool) bool { return in("a") && in("b") || in("c") && in("d") },
			want:  want{"a×b": "check_fail", "c×d": "check_fail", "a×c": "clean", "a×d": "clean", "b×c": "clean", "b×d": "clean"},
		},
		{
			name: "a member broken on its own", agents: []string{"a", "b", "c"}, budget: 10,
			fails: func(in func(string) bool) bool { return in("c") },
			want: want{
				"a×b": "clean",
				"a×c": "unknown: not attributed: c fails against main on its own",
				"b×c": "unknown: not attributed: c fails against main on its own",
			},
		},
		{
			name: "a failure that needs 3 branches", agents: []string{"a", "b", "c", "d"}, budget: 10,
			fails: func(in func(string) bool) bool { return in("a") && in("b") && in("c") },
			want:  want{"a×b": "clean", "a×c": "clean", "a×d": "clean", "b×c": "clean", "b×d": "clean", "c×d": "clean"},
		},
		{
			name: "any 3 of 4 fail", agents: []string{"a", "b", "c", "d"}, budget: 20,
			fails: func(in func(string) bool) bool {
				n := 0
				for _, x := range []string{"a", "b", "c", "d"} {
					if in(x) {
						n++
					}
				}
				return n >= 3
			},
			want: want{
				"a×b": "unknown: " + summaryNeedsThree, "a×c": "unknown: " + summaryNeedsThree, "a×d": "unknown: " + summaryNeedsThree,
				"b×c": "unknown: " + summaryNeedsThree, "b×d": "unknown: " + summaryNeedsThree, "c×d": "unknown: " + summaryNeedsThree,
			},
		},
		{
			name: "budget exhaustion", agents: []string{"a", "b", "c", "d"}, budget: 6,
			fails: func(in func(string) bool) bool { return in("a") && in("d") },
			want: want{
				"b×c": "clean", "b×d": "clean", "c×d": "clean",
				"a×b": "unknown: " + summaryBudget, "a×c": "unknown: " + summaryBudget, "a×d": "unknown: " + summaryBudget,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := testutil.NewRepo(t)
			for _, name := range tt.agents {
				wt := testutil.AddWorktree(t, repo, name)
				testutil.WriteFile(t, wt, "agent-"+name+".txt", name+"\n")
			}
			cfg := testConfig()
			cfg.MaxAttributionChecks, cfg.FlakyRetry = tt.budget, false
			e := newEngine(t, repo.Dir, cfg)
			rr := &ruleRunner{dir: repo.Dir, fails: tt.fails}
			e.runner = rr
			st := tick(t, e)

			if st.AllIn.Result != state.ResultFail {
				t.Fatalf("all-in %+v, want a failure", st.AllIn)
			}
			for pair, w := range tt.want {
				a, b, _ := strings.Cut(pair, "×")
				c := byLabel(t, st, a, b)
				got := c.Kind
				if c.Kind == state.KindUnknown {
					got += ": " + c.Summary
				}
				if got != w {
					t.Errorf("%s = %q, want %q", pair, got, w)
				}
				if c.Kind == state.KindCheckFail && !strings.Contains(c.OutputTail, "broken with") {
					t.Errorf("%s output %q lacks the failing check's output", pair, c.OutputTail)
				}
			}
			// The all-in check runs first; every run after it counts.
			if !slices.Equal(rr.runs[0], tt.agents) {
				t.Fatalf("first run checked %v, want the all-in merge", rr.runs[0])
			}
			if after := len(rr.runs) - 1; after > tt.budget {
				t.Errorf("%d check runs after the all-in failure, budget %d", after, tt.budget)
			}
			// No set is ever checked twice.
			seen := map[string]bool{}
			for _, r := range rr.runs {
				k := strings.Join(r, "+")
				if seen[k] {
					t.Errorf("checked %s twice", k)
				}
				seen[k] = true
			}
		})
	}
}

func TestAC3_1_SemanticConflictDetected(t *testing.T) {
	_, e := demoEngine(t, "rename", "use-old")
	st := tick(t, e)
	c := byLabel(t, st, "feat-a", "feat-b")
	if c.Kind != state.KindCheckFail || !strings.Contains(c.OutputTail, "user_email") {
		t.Fatalf("feat-a × feat-b = %+v, want check_fail with user_email in its output", c)
	}
	if c.Summary != "sh check.sh exited 127" {
		t.Fatalf("summary %q", c.Summary)
	}
	for _, w := range []string{"feat-a", "feat-b"} {
		if k := byLabel(t, st, w, "main").Kind; k != state.KindClean {
			t.Fatalf("%s base cell %s, want clean", w, k)
		}
	}
	for _, cell := range st.Cells {
		if cell.Kind == state.KindTextConflict {
			t.Fatalf("git reported a text conflict: %+v", cell)
		}
	}
}
