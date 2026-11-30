package engine

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/state"
)

// briefFooter ends every brief, so the agent knows where the text came from.
const briefFooter = "This message comes from the Crosscheck tool watching this repository."

// Brief limits (SPEC §6.7).
const (
	briefOutputLines = 10  // first non-empty lines of output
	briefLineChars   = 200 // characters per output line
	briefFiles       = 10  // files listed before "and N more"
)

// Briefs state facts and never tell the agent what to do (SPEC §6.7).

// pairFailBrief tells branch to that it fails the check when merged with
// branch other.
func pairFailBrief(to, toPath, other, check string, r checkResult, timeout time.Duration, otherFiles, otherCommits []string) string {
	lines := []string{
		fmt.Sprintf("Crosscheck: branch %s (worktree %s) fails the project check when merged with branch %s.", one(to), one(toPath), one(other)),
		"Check: " + checkLine(check, r, timeout),
	}
	lines = append(lines, outputLines(r.output)...)
	lines = append(lines,
		fmt.Sprintf("Files %s changed: %s", one(other), fileList(otherFiles)),
		fmt.Sprintf("Recent %s commits: %s", one(other), commitList(otherCommits)),
	)
	return finishBrief(lines)
}

// conflictBrief tells branch to that its changes conflict with other's.
func conflictBrief(to, toPath, other string, files []string) string {
	return finishBrief([]string{
		fmt.Sprintf("Crosscheck: changes in branch %s (worktree %s) conflict with branch %s in: %s", one(to), one(toPath), one(other), fileList(files)),
	})
}

// baseMovedBrief tells branch to that it now fails against base, which
// moved while to's snapshot stayed the same.
func baseMovedBrief(to, toPath, base, oldSHA, newSHA string, subjects []string, check string, r checkResult, timeout time.Duration) string {
	lines := []string{
		fmt.Sprintf("Crosscheck: branch %s (worktree %s) now fails the project check when merged with %s.", one(to), one(toPath), one(base)),
		baseMoveLine(base, oldSHA, newSHA, subjects),
		"Check: " + checkLine(check, r, timeout),
	}
	return finishBrief(append(lines, outputLines(r.output)...))
}

// baseConflictBrief tells branch to that its changes now conflict with
// base, which moved while to's snapshot stayed the same.
func baseConflictBrief(to, toPath, base, oldSHA, newSHA string, subjects, files []string) string {
	return finishBrief([]string{
		fmt.Sprintf("Crosscheck: changes in branch %s (worktree %s) now conflict with %s in: %s", one(to), one(toPath), one(base), fileList(files)),
		baseMoveLine(base, oldSHA, newSHA, subjects),
	})
}

func baseMoveLine(base, oldSHA, newSHA string, subjects []string) string {
	s := fmt.Sprintf("%s moved from %s to %s.", one(base), gitx.Short(oldSHA), gitx.Short(newSHA))
	if len(subjects) > 0 {
		s += fmt.Sprintf(" New commits on %s: %s", one(base), quoted(subjects))
	}
	return s
}

// checkLine is "sh check.sh (exit 127)", or the timeout.
func checkLine(check string, r checkResult, timeout time.Duration) string {
	if r.timedOut {
		return fmt.Sprintf("%s (timed out after %s)", one(check), timeout)
	}
	return fmt.Sprintf("%s (exit %d)", one(check), r.exitCode)
}

// outputLines returns the heading and the first non-empty lines of output,
// each cut to briefLineChars, or nothing when there's no output.
func outputLines(output string) []string {
	var lines []string
	for _, l := range strings.Split(state.Sanitize(output), "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		lines = append(lines, "  "+state.Truncate(l, briefLineChars))
		if len(lines) == briefOutputLines {
			break
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return append([]string{"First lines of output:"}, lines...)
}

func fileList(files []string) string {
	if len(files) == 0 {
		return "none"
	}
	shown := files
	if len(files) > briefFiles {
		shown = files[:briefFiles]
	}
	s := make([]string, len(shown))
	for i, f := range shown {
		s[i] = one(f)
	}
	list := strings.Join(s, ", ")
	if extra := len(files) - len(shown); extra > 0 {
		list += fmt.Sprintf(" and %d more", extra)
	}
	return list
}

func commitList(subjects []string) string {
	if len(subjects) == 0 {
		return "none (uncommitted changes)"
	}
	return quoted(subjects)
}

func quoted(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = `"` + one(s) + `"`
	}
	return strings.Join(q, ", ")
}

// one makes a value safe for a single line of a brief.
func one(s string) string {
	return state.Truncate(strings.ReplaceAll(state.Sanitize(s), "\n", " "), briefLineChars)
}

// finishBrief adds the footer and keeps the brief within MaxBriefChars,
// dropping output lines from the end first.
func finishBrief(lines []string) string {
	join := func(ls []string) string { return strings.Join(append(ls, briefFooter), "\n") }
	text := join(lines)
	for utf8.RuneCountInString(text) > state.MaxBriefChars {
		last := -1
		for i, l := range lines {
			if strings.HasPrefix(l, "  ") {
				last = i
			}
		}
		if last < 0 {
			body := state.Truncate(strings.Join(lines, "\n"), state.MaxBriefChars-utf8.RuneCountInString(briefFooter)-1)
			return body + "\n" + briefFooter
		}
		lines = append(lines[:last], lines[last+1:]...)
		text = join(lines)
	}
	return text
}
