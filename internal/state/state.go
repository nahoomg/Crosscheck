// Package state defines the state file (SPEC §4.6) that the engine writes and
// the TUI, hooks, MCP server and status command read, plus its atomic store
// and the delivered markers that hooks keep.
package state

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Version is the state file version this build reads and writes.
const Version = 1

// Cell kinds.
const (
	KindClean        = "clean"
	KindTextConflict = "text_conflict"
	KindCheckFail    = "check_fail"
	KindChecking     = "checking"
	KindStale        = "stale" // the result predates a newer snapshot or base; a recheck is queued
	KindUnknown      = "unknown"
)

// All-in results.
const (
	ResultPass     = "pass"
	ResultFail     = "fail"
	ResultChecking = "checking"
	ResultUnknown  = "unknown"
)

// Worktree activity.
const (
	ActivityQuiet   = "quiet"
	ActivityEditing = "editing"
)

// BaseID is the b side of a base cell: an agent merged with the base branch.
const BaseID = "base"

// Limits.
const (
	MaxBriefs     = 50   // newest briefs kept
	MaxErrors     = 20   // newest errors kept
	MaxBriefChars = 2000 // characters in one brief
	MaxOutputTail = 4096 // bytes of output kept in a cell
)

// State is the content of <git-common-dir>/crosscheck/state.json.
type State struct {
	Version   int        `json:"version"`
	UpdatedAt time.Time  `json:"updated_at"`
	Base      Base       `json:"base"`
	Worktrees []Worktree `json:"worktrees"`
	AllIn     AllIn      `json:"all_in"`
	Cells     []Cell     `json:"cells"`
	Briefs    []Brief    `json:"briefs"`
	Errors    []Error    `json:"errors"`
}

// Base is the branch agents land on.
type Base struct {
	Name string `json:"name"`
	SHA  string `json:"sha"`
}

// Worktree is one agent.
type Worktree struct {
	ID       string `json:"id"` // first 8 hex characters of the SHA-256 of Path
	Path     string `json:"path"`
	Branch   string `json:"branch"` // "" when HEAD is detached
	Head     string `json:"head"`
	Snapshot string `json:"snapshot"`
	Gen      int    `json:"gen"`
	Activity string `json:"activity"`
	Behind   bool   `json:"behind"`
}

// AllIn is the result of checking every agent merged together.
type AllIn struct {
	Members    []string  `json:"members"`
	Result     string    `json:"result"`
	Summary    string    `json:"summary"`
	OutputTail string    `json:"output_tail"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Cell is the result for a pair of agents, or for one agent and base.
type Cell struct {
	A          string    `json:"a"` // sorts before B by worktree path
	B          string    `json:"b"` // a worktree ID, or BaseID
	Kind       string    `json:"kind"`
	Files      []string  `json:"files"`
	Summary    string    `json:"summary"`
	OutputTail string    `json:"output_tail"`
	Flaky      bool      `json:"flaky"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// IsBase reports whether c is a base cell.
func (c Cell) IsBase() bool { return c.B == BaseID }

// Other returns the side of c that isn't id.
func (c Cell) Other(id string) string {
	if c.A == id {
		return c.B
	}
	return c.A
}

// Involves reports whether id is either side of c.
func (c Cell) Involves(id string) bool { return c.A == id || c.B == id }

// Failing reports whether the cell is a check failure or a text conflict.
func (c Cell) Failing() bool { return c.Kind == KindCheckFail || c.Kind == KindTextConflict }

// Brief is a factual message for one agent.
type Brief struct {
	Seq       int       `json:"seq"`
	Worktree  string    `json:"worktree"`
	CreatedAt time.Time `json:"created_at"`
	Text      string    `json:"text"`
}

// Error is an engine problem worth showing, such as a worktree that vanished.
type Error struct {
	At      time.Time `json:"at"`
	Message string    `json:"message"`
}

// Label names id for people: the worktree's branch, its short HEAD when
// detached, the base branch for BaseID, or id itself when unknown.
func (s *State) Label(id string) string {
	if id == BaseID {
		return s.Base.Name
	}
	if w, ok := s.Worktree(id); ok {
		return w.Label()
	}
	return id
}

// Label names the worktree by branch, or by short HEAD when detached.
func (w Worktree) Label() string {
	if w.Branch != "" {
		return w.Branch
	}
	if len(w.Head) > 7 {
		return w.Head[:7]
	}
	return w.Head
}

// Worktree returns the worktree with id.
func (s *State) Worktree(id string) (Worktree, bool) {
	for _, w := range s.Worktrees {
		if w.ID == id {
			return w, true
		}
	}
	return Worktree{}, false
}

// WorktreeAt returns the worktree containing path: the one whose path is the
// longest prefix of it. Symbolic links in path are resolved when the literal
// path matches nothing.
func (s *State) WorktreeAt(path string) (Worktree, bool) {
	if path == "" {
		return Worktree{}, false
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if w, ok := s.longestPrefix(path); ok {
		return w, true
	}
	if real, err := filepath.EvalSymlinks(path); err == nil && real != path {
		return s.longestPrefix(real)
	}
	return Worktree{}, false
}

func (s *State) longestPrefix(path string) (Worktree, bool) {
	var best Worktree
	found := false
	for _, w := range s.Worktrees {
		if (path == w.Path || strings.HasPrefix(path, w.Path+string(os.PathSeparator))) && len(w.Path) > len(best.Path) {
			best, found = w, true
		}
	}
	return best, found
}

// Cell returns the cell for a and b, in either order.
func (s *State) Cell(a, b string) (Cell, bool) {
	for _, c := range s.Cells {
		if (c.A == a && c.B == b) || (c.A == b && c.B == a) {
			return c, true
		}
	}
	return Cell{}, false
}

// CellsFor returns the cells involving id, in state order.
func (s *State) CellsFor(id string) []Cell {
	var cells []Cell
	for _, c := range s.Cells {
		if c.Involves(id) {
			cells = append(cells, c)
		}
	}
	return cells
}

// LatestBrief returns id's newest brief.
func (s *State) LatestBrief(id string) (Brief, bool) {
	var latest Brief
	found := false
	for _, b := range s.Briefs {
		if b.Worktree == id && (!found || b.Seq > latest.Seq) {
			latest, found = b, true
		}
	}
	return latest, found
}

// BriefsAfter returns id's briefs with a seq above after, oldest first.
func (s *State) BriefsAfter(id string, after int) []Brief {
	var briefs []Brief
	for _, b := range s.Briefs {
		if b.Worktree == id && b.Seq > after {
			briefs = append(briefs, b)
		}
	}
	return briefs
}

// MaxSeq returns the highest brief seq, or 0.
func (s *State) MaxSeq() int {
	seq := 0
	for _, b := range s.Briefs {
		seq = max(seq, b.Seq)
	}
	return seq
}

// AddBrief appends b and keeps the newest MaxBriefs briefs.
func (s *State) AddBrief(b Brief) {
	s.Briefs = append(s.Briefs, b)
	if n := len(s.Briefs); n > MaxBriefs {
		s.Briefs = append([]Brief(nil), s.Briefs[n-MaxBriefs:]...)
	}
}

// AddError appends an error and keeps the newest MaxErrors errors.
func (s *State) AddError(at time.Time, msg string) {
	s.Errors = append(s.Errors, Error{At: at, Message: msg})
	if n := len(s.Errors); n > MaxErrors {
		s.Errors = append([]Error(nil), s.Errors[n-MaxErrors:]...)
	}
}

// normalize replaces nil slices with empty ones, so JSON shows [] not null.
func (s *State) normalize() {
	if s.Worktrees == nil {
		s.Worktrees = []Worktree{}
	}
	if s.Cells == nil {
		s.Cells = []Cell{}
	}
	if s.Briefs == nil {
		s.Briefs = []Brief{}
	}
	if s.Errors == nil {
		s.Errors = []Error{}
	}
	if s.AllIn.Members == nil {
		s.AllIn.Members = []string{}
	}
	if s.AllIn.Result == "" {
		s.AllIn.Result = ResultUnknown
	}
	for i := range s.Cells {
		if s.Cells[i].Files == nil {
			s.Cells[i].Files = []string{}
		}
	}
}
