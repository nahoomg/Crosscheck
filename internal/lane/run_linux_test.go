//go:build linux

package lane

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// groupMembers lists the live processes in process group pgid, from /proc.
func groupMembers(t *testing.T, pgid int) []int {
	t.Helper()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatal(err)
	}
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue // exited while we looked
		}
		// Fields after the command name, which is in parentheses: state, ppid, pgrp.
		s := string(data)
		fields := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
		if len(fields) < 3 || fields[0] == "Z" {
			continue
		}
		if g, _ := strconv.Atoi(fields[2]); g == pgid {
			pids = append(pids, pid)
		}
	}
	return pids
}

// poll calls cond until it's true or the deadline passes.
func poll(t *testing.T, within time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %v waiting for %s", within, what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAC3_2_CancelKillsProcessGroup(t *testing.T) {
	for name, script := range map[string]string{
		"children exit on SIGTERM": "sleep 30 & sleep 30",
		"children ignore SIGTERM":  "trap '' TERM; sleep 30 & sleep 30",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := shell(ctx, dir, "1", "check", "echo $$ > pid; "+script, time.Minute)
				done <- err
			}()

			var pgid int
			poll(t, 5*time.Second, "the check to start", func() bool {
				b, err := os.ReadFile(filepath.Join(dir, "pid"))
				pgid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
				return err == nil && pgid > 0
			})
			poll(t, 5*time.Second, "both sleeps to start", func() bool { return len(groupMembers(t, pgid)) >= 3 })

			start := time.Now()
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("err = %v, want context.Canceled", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("shell didn't return after cancel")
			}
			poll(t, 3*time.Second-time.Since(start), "the process group to die", func() bool { return len(groupMembers(t, pgid)) == 0 })
			t.Logf("process group %d gone %v after cancel", pgid, time.Since(start).Round(time.Millisecond))
		})
	}
}
