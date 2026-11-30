package state

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

var t0 = time.Date(2026, 12, 3, 10, 15, 4, 0, time.UTC)

func sample() State {
	return State{
		Version:   Version,
		UpdatedAt: t0,
		Base:      Base{Name: "main", SHA: "3f2a9c1e5b7d"},
		Worktrees: []Worktree{
			{ID: "a1b2c3d4", Path: "/home/me/app-feat-a", Branch: "feat-a", Head: "3f2a9c1", Snapshot: "77f0e1b", Gen: 7, Activity: ActivityQuiet},
			{ID: "e5f6a7b8", Path: "/home/me/app-feat-b", Branch: "feat-b", Head: "3f2a9c1", Snapshot: "b02c4d9", Gen: 4, Activity: ActivityEditing},
		},
		AllIn: AllIn{
			Members: []string{"a1b2c3d4", "e5f6a7b8"}, Result: ResultFail, Summary: "sh check.sh exited 127",
			OutputTail: "bin/invoice.sh: 4: user_email: not found\n", UpdatedAt: t0,
		},
		Cells: []Cell{
			{A: "a1b2c3d4", B: BaseID, Kind: KindClean, Files: []string{"bin/welcome.sh", "lib/user.sh"}, Summary: "sh check.sh passed", UpdatedAt: t0},
			{
				A: "a1b2c3d4", B: "e5f6a7b8", Kind: KindCheckFail, Files: []string{"bin/invoice.sh"}, Summary: "sh check.sh exited 127",
				OutputTail: "bin/invoice.sh: 4: user_email: not found\n", UpdatedAt: t0,
			},
		},
		Briefs: []Brief{{Seq: 12, Worktree: "e5f6a7b8", CreatedAt: t0, Text: "Crosscheck: branch feat-b fails."}},
		Errors: []Error{{At: t0, Message: "worktree /x vanished"}},
	}
}

func TestStoreWriteReadRoundTrip(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "crosscheck"))
	want := sample()
	if err := s.Write(want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read back\n%+v\nwant\n%+v", got, want)
	}
}

func TestStoreWritesEmptyListsNotNull(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "crosscheck"))
	if err := s.Write(State{Base: Base{Name: "main"}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"worktrees": []`, `"cells": []`, `"briefs": []`, `"errors": []`, `"members": []`, `"result": "unknown"`, `"version": 1`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("state file lacks %s:\n%s", want, data)
		}
	}
}

func TestStoreFileModes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "crosscheck")
	if err := os.Mkdir(dir, 0o755); err != nil { //nolint:gosec // the test checks that Write tightens it
		t.Fatal(err)
	}
	s := NewStore(dir)
	if err := s.Write(sample()); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteDelivered("a1b2c3d4", 3); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]fs.FileMode{
		dir:                             0o700 | fs.ModeDir,
		s.Path():                        0o600,
		filepath.Join(dir, "delivered"): 0o700 | fs.ModeDir,
		filepath.Join(dir, "delivered", "a1b2c3d4"): 0o600,
	} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode() != want {
			t.Errorf("%s: mode %v, want %v", path, fi.Mode(), want)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("temporary file left behind: %s", e.Name())
		}
	}
}

func TestStoreAtomicWriteConcurrentReaders(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "crosscheck"))
	if err := s.Write(sample()); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 100)
	for range 100 {
		wg.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				if _, err := s.Read(); err != nil {
					errs <- err
					return
				}
			}
		})
	}
	for i := range 200 {
		st := sample()
		// Vary the size so a torn write would be visible as bad JSON.
		st.AllIn.OutputTail = strings.Repeat(fmt.Sprintf("line %d\n", i), i%37)
		if err := s.Write(st); err != nil {
			t.Fatal(err)
		}
	}
	close(done)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("a reader saw a partial file: %v", err)
	}
}

func TestStoreRejectsUnknownVersion(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "crosscheck"))
	if err := EnsureDir(s.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(), []byte(`{"version": 2, "cells": "a new format"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := s.Read()
	if !errors.Is(err, ErrUnknownVersion) || !strings.Contains(err.Error(), "version 2") {
		t.Fatalf("err = %v, want ErrUnknownVersion naming version 2", err)
	}
}

func TestStoreReadMissing(t *testing.T) {
	_, err := NewStore(t.TempDir()).Read()
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want ErrNotExist", err)
	}
}

func TestDeliveredMarkerRoundTrip(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "crosscheck"))
	if seq, err := s.ReadDelivered("a1b2c3d4"); err != nil || seq != 0 {
		t.Fatalf("missing marker: %d, %v; want 0, nil", seq, err)
	}
	for _, seq := range []int{12, 15} {
		if err := s.WriteDelivered("a1b2c3d4", seq); err != nil {
			t.Fatal(err)
		}
		if got, err := s.ReadDelivered("a1b2c3d4"); err != nil || got != seq {
			t.Fatalf("marker = %d, %v; want %d", got, err, seq)
		}
	}
	if seq, _ := s.ReadDelivered("e5f6a7b8"); seq != 0 {
		t.Fatalf("other worktree's marker = %d, want 0", seq)
	}
	for _, bad := range []string{"../../etc", "A1B2C3D4", "a1b2c3d", ""} {
		if err := s.WriteDelivered(bad, 1); err == nil {
			t.Errorf("WriteDelivered accepted id %q", bad)
		}
	}
}

func TestBriefAndErrorRingsKeepNewest(t *testing.T) {
	var st State
	for i := 1; i <= 60; i++ {
		st.AddBrief(Brief{Seq: i, Worktree: "a1b2c3d4"})
		st.AddError(t0, fmt.Sprintf("error %d", i))
	}
	if len(st.Briefs) != MaxBriefs || st.Briefs[0].Seq != 11 || st.Briefs[MaxBriefs-1].Seq != 60 {
		t.Fatalf("briefs %d..%d (%d)", st.Briefs[0].Seq, st.Briefs[len(st.Briefs)-1].Seq, len(st.Briefs))
	}
	if len(st.Errors) != MaxErrors || st.Errors[0].Message != "error 41" {
		t.Fatalf("errors start at %q (%d)", st.Errors[0].Message, len(st.Errors))
	}
	if st.MaxSeq() != 60 {
		t.Fatalf("MaxSeq = %d", st.MaxSeq())
	}
}

func TestQueries(t *testing.T) {
	st := sample()
	st.Worktrees = append(st.Worktrees,
		Worktree{ID: "c0ffee00", Path: "/home/me/app-feat-a/nested", Branch: "nested"},
		Worktree{ID: "deadbeef", Path: "/home/me/app-feat-ab", Head: "0123456789abcdef"})
	st.AddBrief(Brief{Seq: 13, Worktree: "e5f6a7b8", Text: "newer"})
	st.AddBrief(Brief{Seq: 14, Worktree: "a1b2c3d4", Text: "for a"})

	for path, want := range map[string]string{
		"/home/me/app-feat-a":                "a1b2c3d4",
		"/home/me/app-feat-a/lib/user.sh":    "a1b2c3d4",
		"/home/me/app-feat-a/nested/x.go":    "c0ffee00",
		"/home/me/app-feat-ab/y.go":          "deadbeef",
		"/home/me/app-feat-b/../app-feat-b/": "e5f6a7b8",
	} {
		w, ok := st.WorktreeAt(path)
		if !ok || w.ID != want {
			t.Errorf("WorktreeAt(%q) = %q, %v; want %q", path, w.ID, ok, want)
		}
	}
	if _, ok := st.WorktreeAt("/home/me/app"); ok {
		t.Error("WorktreeAt matched a path outside every worktree")
	}
	if got := st.Label("deadbeef"); got != "0123456" {
		t.Errorf("detached label = %q", got)
	}
	if st.Label(BaseID) != "main" || st.Label("e5f6a7b8") != "feat-b" {
		t.Error("labels wrong")
	}
	if cells := st.CellsFor("e5f6a7b8"); len(cells) != 1 || cells[0].Other("e5f6a7b8") != "a1b2c3d4" {
		t.Errorf("CellsFor = %+v", cells)
	}
	if c, ok := st.Cell("e5f6a7b8", "a1b2c3d4"); !ok || c.Kind != KindCheckFail || !c.Failing() {
		t.Errorf("Cell = %+v, %v", c, ok)
	}
	if b, ok := st.LatestBrief("e5f6a7b8"); !ok || b.Seq != 13 {
		t.Errorf("LatestBrief = %+v, %v", b, ok)
	}
	if bs := st.BriefsAfter("e5f6a7b8", 12); len(bs) != 1 || bs[0].Text != "newer" {
		t.Errorf("BriefsAfter = %+v", bs)
	}
}

func TestWorktreeAtResolvesSymlinks(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(root, "app")
	if err := os.Mkdir(real, 0o750); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	st := State{Worktrees: []Worktree{{ID: "a1b2c3d4", Path: real}}}
	if w, ok := st.WorktreeAt(link); !ok || w.ID != "a1b2c3d4" {
		t.Fatalf("WorktreeAt(symlink) = %+v, %v", w, ok)
	}
}

func TestSanitize(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[31mred\x1b[0m text":                "red text",
		"bold \x1b[1;4mand\x1b[m under":          "bold and under",
		"title\x1b]0;evil\x07 after":             "title after",
		"link \x1b]8;;http://x\x1b\\here":        "link here",
		"keep\nnewlines\tand tabs\r\n":           "keep\nnewlines and tabs\n",
		"bell\x07 nul\x00 del\x7f c1\u009b done": "bell nul del c1 done",
		"bad \xff utf8":                          "bad \uFFFD utf8",
		"lone escape \x1b":                       "lone escape ",
	} {
		if got := Sanitize(in); got != want {
			t.Errorf("Sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTruncateAndTail(t *testing.T) {
	if got := Truncate("héllo wörld", 5); got != "héll…" || utf8.RuneCountInString(got) != 5 {
		t.Errorf("Truncate = %q", got)
	}
	if got := Truncate("short", 10); got != "short" {
		t.Errorf("Truncate = %q", got)
	}
	if got := Tail("ab€cd", 4); got != "cd" {
		t.Errorf("Tail cut inside a character: %q", got)
	}
	if got := Tail("abc", 10); got != "abc" {
		t.Errorf("Tail = %q", got)
	}
}
