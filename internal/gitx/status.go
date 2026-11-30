package gitx

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// StatusEntry is one changed path from `git status --porcelain=v2`.
type StatusEntry struct {
	Kind     byte   // '1' changed, '2' renamed or copied, 'u' unmerged, '?' untracked
	XY       string // index and worktree status letters; "??" for untracked
	Path     string
	OrigPath string // the source path of a rename or copy
}

// Status lists the worktree's changed and untracked paths. Ignored paths are
// left out.
func (r *Repo) Status(ctx context.Context, wt string) ([]StatusEntry, error) {
	_, entries, err := status(ctx, wt)
	return entries, err
}

// status runs porcelain v2 status with branch headers, so one process returns
// both the HEAD commit and the changed paths.
func status(ctx context.Context, wt string) (head string, entries []StatusEntry, err error) {
	out, err := run(ctx, wt, nil, "status", "--porcelain=v2", "-z", "--branch", "--untracked-files=all")
	if err != nil {
		return "", nil, fmt.Errorf("reading status of %s: %w", wt, err)
	}
	return parseStatus(string(out))
}

// parseStatus parses `git status --porcelain=v2 -z --branch` output.
func parseStatus(out string) (head string, entries []StatusEntry, err error) {
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if f == "" {
			continue
		}
		switch f[0] {
		case '#':
			if oid, ok := strings.CutPrefix(f, "# branch.oid "); ok && oid != "(initial)" {
				head = oid
			}
		case '1':
			p := strings.SplitN(f, " ", 9)
			if len(p) != 9 {
				return "", nil, fmt.Errorf("parsing status line %q", f)
			}
			entries = append(entries, StatusEntry{Kind: '1', XY: p[1], Path: p[8]})
		case '2':
			p := strings.SplitN(f, " ", 10)
			if len(p) != 10 || i+1 >= len(fields) {
				return "", nil, fmt.Errorf("parsing status line %q", f)
			}
			i++
			entries = append(entries, StatusEntry{Kind: '2', XY: p[1], Path: p[9], OrigPath: fields[i]})
		case 'u':
			p := strings.SplitN(f, " ", 11)
			if len(p) != 11 {
				return "", nil, fmt.Errorf("parsing status line %q", f)
			}
			entries = append(entries, StatusEntry{Kind: 'u', XY: p[1], Path: p[10]})
		case '?':
			entries = append(entries, StatusEntry{Kind: '?', XY: "??", Path: strings.TrimPrefix(f, "? ")})
		case '!':
			// Ignored paths only appear with --ignored, which isn't used.
		default:
			return "", nil, fmt.Errorf("parsing status line %q: unknown entry type", f)
		}
	}
	return head, entries, nil
}

// Fingerprint summarises the worktree's state (SPEC §6.2): its HEAD, and each
// changed path with its size and modification time. Any edit changes it.
func (r *Repo) Fingerprint(ctx context.Context, wt string) (string, error) {
	head, entries, err := status(ctx, wt)
	if err != nil {
		return "", err
	}
	paths := make([]string, 0, len(entries))
	for _, e := range entries {
		paths = append(paths, e.Path)
		if e.OrigPath != "" {
			paths = append(paths, e.OrigPath)
		}
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)

	h := sha256.New()
	_, _ = fmt.Fprintf(h, "head %s\n", head)
	for _, p := range paths {
		fi, err := os.Lstat(filepath.Join(wt, p))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			_, _ = fmt.Fprintf(h, "%s\x00missing\n", p)
		case err != nil:
			return "", fmt.Errorf("fingerprinting %s: %w", p, err)
		default:
			_, _ = fmt.Fprintf(h, "%s\x00%d\x00%d\n", p, fi.Size(), fi.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
