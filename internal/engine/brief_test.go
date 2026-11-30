package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nahoomg/crosscheck/internal/demo"
	"github.com/nahoomg/crosscheck/internal/state"
	"github.com/nahoomg/crosscheck/internal/testutil"
)

const specOutput = "bin/invoice.sh: 4: user_email: not found\n"

func TestBriefFormatsMatchSpec(t *testing.T) {
	r := checkResult{exitCode: 127, output: specOutput}
	pair := pairFailBrief("feat-b", "/home/me/app-feat-b", "feat-a", "sh check.sh", r, 5*time.Minute,
		[]string{"lib/user.sh", "bin/welcome.sh"}, nil)
	wantPair := `Crosscheck: branch feat-b (worktree /home/me/app-feat-b) fails the project check when merged with branch feat-a.
Check: sh check.sh (exit 127)
First lines of output:
  bin/invoice.sh: 4: user_email: not found
Files feat-a changed: lib/user.sh, bin/welcome.sh
Recent feat-a commits: none (uncommitted changes)
This message comes from the Crosscheck tool watching this repository.`
	if pair != wantPair {
		t.Errorf("pair brief:\n%s\nwant:\n%s", pair, wantPair)
	}

	conflict := conflictBrief("feat-b", "/home/me/app-feat-b", "feat-c", []string{"lib/user.sh"})
	wantConflict := `Crosscheck: changes in branch feat-b (worktree /home/me/app-feat-b) conflict with branch feat-c in: lib/user.sh
This message comes from the Crosscheck tool watching this repository.`
	if conflict != wantConflict {
		t.Errorf("conflict brief:\n%s\nwant:\n%s", conflict, wantConflict)
	}

	moved := baseMovedBrief("feat-b", "/home/me/app-feat-b", "main", "3f2a9c1e5b7d", "8d41e02aaaaa",
		[]string{"Merge branch 'feat-a' (crosscheck land)"}, "sh check.sh", r, 5*time.Minute)
	wantMoved := `Crosscheck: branch feat-b (worktree /home/me/app-feat-b) now fails the project check when merged with main.
main moved from 3f2a9c1 to 8d41e02. New commits on main: "Merge branch 'feat-a' (crosscheck land)"
Check: sh check.sh (exit 127)
First lines of output:
  bin/invoice.sh: 4: user_email: not found
This message comes from the Crosscheck tool watching this repository.`
	if moved != wantMoved {
		t.Errorf("base moved brief:\n%s\nwant:\n%s", moved, wantMoved)
	}

	timedOut := pairFailBrief("x", "/x", "y", "make test", checkResult{timedOut: true}, 5*time.Minute, nil, []string{"one", "two"})
	if !strings.Contains(timedOut, "Check: make test (timed out after 5m0s)") || !strings.Contains(timedOut, `Recent y commits: "one", "two"`) ||
		strings.Contains(timedOut, "First lines of output") {
		t.Errorf("timeout brief:\n%s", timedOut)
	}
}

// assertSafeBrief checks AC4.4 on one brief.
func assertSafeBrief(t *testing.T, text string) {
	t.Helper()
	if n := utf8.RuneCountInString(text); n > state.MaxBriefChars {
		t.Fatalf("brief has %d characters, limit %d", n, state.MaxBriefChars)
	}
	for _, r := range text {
		if r == '\x1b' || (r != '\n' && unicode.IsControl(r)) {
			t.Fatalf("brief contains control character %U:\n%q", r, text)
		}
	}
	if !strings.HasSuffix(text, briefFooter) {
		t.Fatalf("brief lacks the footer:\n%s", text)
	}
}

func TestAC4_4_BriefSanitizedAndCapped(t *testing.T) {
	noisy := strings.Repeat("\x1b[31merror\x1b[0m\tin step \x07"+strings.Repeat("x", 300)+"\r\n", 500)
	var files []string
	for i := range 50 {
		files = append(files, fmt.Sprintf("dir/file%02d\x1b[1m.go", i))
	}
	text := pairFailBrief("feat-\x1b[2Jb", "/tmp/w\x00here", "feat-a\nsecond line", "sh check.sh", checkResult{exitCode: 1, output: noisy},
		time.Minute, files, []string{"subject \x1b]0;title\x07 end"})
	assertSafeBrief(t, text)
	if !strings.HasPrefix(text, "Crosscheck: branch feat-b (worktree /tmp/where) fails the project check when merged with branch feat-a second line.") {
		t.Fatalf("first line: %q", strings.SplitN(text, "\n", 2)[0])
	}
	if !strings.Contains(text, "and 40 more") {
		t.Fatal("long file list not shortened")
	}
	if n := strings.Count(text, "\n  "); n > briefOutputLines {
		t.Fatalf("%d output lines, want at most %d", n, briefOutputLines)
	}

	// Values too long to fit even without output: the body is cut, the footer stays.
	long := strings.Repeat("y", 5000)
	var longFiles []string
	for range 10 {
		longFiles = append(longFiles, long)
	}
	assertSafeBrief(t, pairFailBrief(long, long, long, long, checkResult{output: noisy}, time.Minute, longFiles, []string{long, long, long}))
	assertSafeBrief(t, conflictBrief(long, long, long, longFiles))
}

// landA commits feat-a and merges it into main the way crosscheck land does.
func landA(t *testing.T, dir string) {
	t.Helper()
	if err := demo.Step(context.Background(), "commit-a", dir); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, filepath.Join(dir, "main"), "merge", "-q", "--no-ff", "--no-edit", "-m", "Merge branch 'feat-a' (crosscheck land)", "feat-a")
}

func briefsFor(st state.State, label string) []state.Brief {
	var out []state.Brief
	for _, b := range st.Briefs {
		if st.Label(b.Worktree) == label {
			out = append(out, b)
		}
	}
	return out
}

func TestPairFailBriefsGoToBothAgents(t *testing.T) {
	dir, e := demoEngine(t, "rename", "use-old")
	st := tick(t, e)
	if len(st.Briefs) != 2 {
		t.Fatalf("%d briefs, want one per agent: %+v", len(st.Briefs), st.Briefs)
	}
	toB := briefsFor(st, "feat-b")
	if len(toB) != 1 {
		t.Fatalf("briefs for feat-b: %+v", toB)
	}
	for _, want := range []string{
		"Crosscheck: branch feat-b (worktree " + filepath.Join(dir, "feat-b") + ") fails the project check when merged with branch feat-a.",
		"Check: sh check.sh (exit 127)",
		"user_email",
		"Files feat-a changed: bin/welcome.sh, lib/user.sh",
		"Recent feat-a commits: none (uncommitted changes)",
	} {
		if !strings.Contains(toB[0].Text, want) {
			t.Errorf("brief for feat-b lacks %q:\n%s", want, toB[0].Text)
		}
	}
	toA := briefsFor(st, "feat-a")
	if len(toA) != 1 || !strings.Contains(toA[0].Text, "merged with branch feat-b.") || !strings.Contains(toA[0].Text, "Files feat-b changed: bin/invoice.sh") {
		t.Fatalf("brief for feat-a: %+v", toA)
	}
	for _, b := range st.Briefs {
		assertSafeBrief(t, b.Text)
	}
}

func TestBriefOnlyOnTransition(t *testing.T) {
	_, e := demoEngine(t, "rename", "use-old")
	first := tick(t, e)
	second := tick(t, e)
	third := tick(t, e)
	if len(first.Briefs) != 2 || len(second.Briefs) != 2 || len(third.Briefs) != 2 {
		t.Fatalf("briefs %d, %d, %d; a persisting failure must not repeat its brief", len(first.Briefs), len(second.Briefs), len(third.Briefs))
	}
}

func TestBriefSeqContinuesAcrossRuns(t *testing.T) {
	dir, e := demoEngine(t)
	st := tick(t, e)
	st.AddBrief(state.Brief{Seq: 41, Worktree: st.Worktrees[0].ID, CreatedAt: st.UpdatedAt, Text: "from an earlier run"})
	if err := e.store.Write(st); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"rename", "use-old"} {
		if err := demo.Step(context.Background(), step, dir); err != nil {
			t.Fatal(err)
		}
	}
	st = tick(t, newEngine(t, filepath.Join(dir, "main"), e.cfg))
	var seqs []int
	for _, b := range st.Briefs {
		seqs = append(seqs, b.Seq)
	}
	if fmt.Sprint(seqs) != "[41 42 43]" {
		t.Fatalf("seqs %v, want the new briefs numbered after 41", seqs)
	}
}

func TestAC4_5_BaseMoveBrief(t *testing.T) {
	dir, e := demoEngine(t, "rename", "use-old")
	before := tick(t, e)
	if c := byLabel(t, before, "feat-b", "main"); c.Kind != state.KindClean {
		t.Fatalf("feat-b's base cell starts %s", c.Kind)
	}
	oldBase := before.Base.SHA
	landA(t, dir)

	after := tick(t, e)
	if c := byLabel(t, after, "feat-b", "main"); c.Kind != state.KindCheckFail {
		t.Fatalf("feat-b's base cell %+v, want check_fail after main moved", c)
	}
	if worktreeByLabel(t, after, "feat-b").Snapshot != worktreeByLabel(t, before, "feat-b").Snapshot {
		t.Fatal("feat-b's snapshot changed; the test needs it unchanged")
	}
	newBriefs := after.Briefs[len(before.Briefs):]
	if len(newBriefs) != 1 || after.Label(newBriefs[0].Worktree) != "feat-b" {
		t.Fatalf("new briefs %+v, want one for feat-b", newBriefs)
	}
	text := newBriefs[0].Text
	for _, want := range []string{
		"Crosscheck: branch feat-b (worktree " + filepath.Join(dir, "feat-b") + ") now fails the project check when merged with main.",
		fmt.Sprintf("main moved from %s to %s.", oldBase[:7], after.Base.SHA[:7]),
		`New commits on main: "Merge branch 'feat-a' (crosscheck land)"`,
		"user_email",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("base move brief lacks %q:\n%s", want, text)
		}
	}
	assertSafeBrief(t, text)
}

func TestBaseFailureAfterOwnChangeSendsNoBrief(t *testing.T) {
	dir, e := demoEngine(t)
	before := tick(t, e)
	testutil.WriteFile(t, filepath.Join(dir, "feat-a"), "bin/broken.sh", "exit 1\n")
	after := tick(t, e)
	if c := byLabel(t, after, "feat-a", "main"); c.Kind != state.KindCheckFail {
		t.Fatalf("feat-a's base cell %+v, want check_fail", c)
	}
	if len(after.Briefs) != len(before.Briefs) {
		t.Fatalf("briefs %+v; a failure caused by the agent's own change sends none", after.Briefs)
	}
	if c := byLabel(t, after, "feat-a", "feat-b"); c.Kind != state.KindUnknown || !strings.Contains(c.Summary, "feat-a fails against main on its own") {
		t.Fatalf("pair with a broken agent %+v", c)
	}
}
