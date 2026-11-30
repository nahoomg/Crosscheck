package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ErrUnknownVersion means the state file was written by an incompatible
// version of Crosscheck.
var ErrUnknownVersion = errors.New("unknown state file version")

// Store reads and writes the files under <git-common-dir>/crosscheck.
type Store struct {
	dir string
}

// NewStore returns a store for dir. Nothing is created until the first write.
func NewStore(dir string) *Store { return &Store{dir: dir} }

// Dir is the directory the store manages.
func (s *Store) Dir() string { return s.dir }

// Path is the state file.
func (s *Store) Path() string { return filepath.Join(s.dir, "state.json") }

// Read loads the state file. A missing file returns an error that satisfies
// errors.Is(err, fs.ErrNotExist); another version returns ErrUnknownVersion.
func (s *Store) Read() (State, error) {
	data, err := os.ReadFile(s.Path())
	if err != nil {
		return State{}, fmt.Errorf("reading the state file: %w", err)
	}
	var probe struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return State{}, fmt.Errorf("parsing %s: %w", s.Path(), err)
	}
	if probe.Version != Version {
		return State{}, fmt.Errorf("%w %d in %s (this build reads version %d)", ErrUnknownVersion, probe.Version, s.Path(), Version)
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return State{}, fmt.Errorf("parsing %s: %w", s.Path(), err)
	}
	return st, nil
}

// Write replaces the state file atomically: a temporary file in the same
// directory is written, synced and renamed over the old one, so readers see
// either the old state or the new one.
func (s *Store) Write(st State) error {
	if err := EnsureDir(s.dir); err != nil {
		return err
	}
	st.Version = Version
	st.normalize()
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding state: %w", err)
	}
	return writeAtomic(s.Path(), append(data, '\n'))
}

var idRE = regexp.MustCompile(`^[0-9a-f]{8}$`)

func (s *Store) markerPath(id string) (string, error) {
	if !idRE.MatchString(id) {
		return "", fmt.Errorf("invalid worktree id %q", id)
	}
	return filepath.Join(s.dir, "delivered", id), nil
}

// ReadDelivered returns the last brief seq delivered to worktree id, or 0.
func (s *Store) ReadDelivered(id string) (int, error) {
	p, err := s.markerPath(id)
	if err != nil {
		return 0, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("reading delivered marker: %w", err)
	}
	seq, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0, fmt.Errorf("parsing delivered marker %s: %w", p, err)
	}
	return seq, nil
}

// WriteDelivered records seq as the last brief delivered to worktree id.
// Only hooks call it, so hooks and the engine never write the same file.
func (s *Store) WriteDelivered(id string, seq int) error {
	p, err := s.markerPath(id)
	if err != nil {
		return err
	}
	if err := EnsureDir(filepath.Dir(p)); err != nil {
		return err
	}
	return writeAtomic(p, []byte(strconv.Itoa(seq)+"\n"))
}

// EnsureDir creates dir, and any missing parents, with mode 0700, and sets
// 0700 on dir itself if it already existed.
func EnsureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // G302 expects a file; a directory needs the execute bit
		return fmt.Errorf("setting the mode of %s: %w", dir, err)
	}
	return nil
}

// writeAtomic writes data to path with mode 0600 through a synced temporary
// file and a rename.
func writeAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("creating a temporary file in %s: %w", dir, err)
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("writing %s: %w", tmp, err)
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return fmt.Errorf("setting the mode of %s: %w", tmp, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("syncing %s: %w", tmp, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	// Persist the rename. Failing here loses durability, not correctness.
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
