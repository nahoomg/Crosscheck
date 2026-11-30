package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nahoomg/crosscheck/internal/demo"
)

func TestDemoStepCommand(t *testing.T) {
	dir := t.TempDir()
	if code, _, errOut := runIn(t, "", "demo", "step", "setup", dir); code != exitOK {
		t.Fatalf("demo step setup: exit %d: %s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "main", "check.sh")); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runIn(t, "", "demo", "step", "dance", dir); code != exitUsage || !strings.Contains(errOut, "unknown demo step") {
		t.Fatalf("unknown step: exit %d, %q", code, errOut)
	}
	if code, _, _ := runIn(t, "", "demo", "step", "setup"); code != exitUsage {
		t.Fatalf("missing dir: exit %d", code)
	}
	if code, _, errOut := runIn(t, "", "demo", "step", "setup", dir); code != exitFailure || errOut == "" {
		t.Fatalf("setup twice: exit %d, %q", code, errOut)
	}
	_, _, usage := runIn(t, "", "nope")
	if strings.Contains(usage, "demo step") || !strings.Contains(usage, "demo [--keep] [--headless]") {
		t.Fatalf("usage must list demo but hide demo step:\n%s", usage)
	}
}

// lineTimes records when each output line arrives.
type lineTimes struct {
	mu    sync.Mutex
	start time.Time
	buf   strings.Builder
	at    []time.Duration
}

func (l *lineTimes) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for range strings.Count(string(p), "\n") {
		l.at = append(l.at, time.Since(l.start))
	}
	return l.buf.Write(p)
}

func TestAC5_8_DemoHeadlessFinishes(t *testing.T) {
	if testing.Short() {
		t.Skip("the tour takes about 30 seconds")
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	out := &lineTimes{start: time.Now()}
	var errb bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	code := runAt(ctx, "", []string{"demo", "--headless"}, IO{In: strings.NewReader(""), Out: out, Err: &errb}, devBuild)
	if code != exitOK {
		t.Fatalf("exit %d: %s\n%s", code, errb.String(), out.buf.String())
	}
	lines := strings.Split(strings.TrimSpace(out.buf.String()), "\n")
	if !strings.HasPrefix(lines[0], "demo repository: "+tmp) {
		t.Fatalf("first line %q", lines[0])
	}
	if got, want := lines[1:], demo.Narration(); !slices.Equal(got, want) {
		t.Fatalf("narration:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// The red cell's narration comes within 30 s of the start (AC5.8).
	if red := out.at[4]; red > 30*time.Second {
		t.Fatalf("feat-a × feat-b turned red after %v", red)
	}
	t.Logf("red after %v, finished after %v", out.at[4].Round(time.Second), out.at[len(out.at)-1].Round(time.Second))
	entries, err := os.ReadDir(tmp)
	if err != nil || len(entries) != 0 {
		t.Fatalf("the demo repository wasn't removed: %v %v", entries, err)
	}
}
