// Package mcpserver serves Crosscheck's state to MCP clients over stdio
// (SPEC §4.4). Its tools only read the state file.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/state"
)

// StatusInput is the input of crosscheck_status.
type StatusInput struct {
	Worktree string `json:"worktree,omitempty" jsonschema:"absolute path inside an agent worktree; when given, only the cells involving that worktree are returned"`
}

// StatusOutput is the output of crosscheck_status: parts of the state file.
type StatusOutput struct {
	Base      state.Base   `json:"base"`
	AllIn     state.AllIn  `json:"all_in"`
	Cells     []state.Cell `json:"cells"`
	UpdatedAt time.Time    `json:"updated_at"`
}

// BriefInput is the input of crosscheck_brief.
type BriefInput struct {
	Worktree string `json:"worktree" jsonschema:"absolute path inside an agent worktree"`
}

// BriefOutput is the output of crosscheck_brief.
type BriefOutput struct {
	Found     bool   `json:"found"`
	Brief     string `json:"brief"`
	CreatedAt string `json:"created_at"`
}

// New returns a server whose tools read the state of the repository that
// contains dir, or the one containing the worktree a call names.
func New(dir, version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "crosscheck", Version: version}, nil)
	h := &handlers{dir: dir}
	mcp.AddTool(s, &mcp.Tool{
		Name: "crosscheck_status",
		Description: "Crosscheck's latest results: the base branch, the check of every agent's work merged together, " +
			"and one cell per pair of agent worktrees and per agent merged with base. A check_fail cell means the merge " +
			"fails the project's check; text_conflict means git can't merge it cleanly.",
	}, h.status)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "crosscheck_brief",
		Description: "The latest brief Crosscheck wrote for an agent worktree: a short factual note about how its branch breaks when merged.",
	}, h.brief)
	return s
}

// Run serves the tools over stdin and stdout until the client leaves or ctx
// ends.
func Run(ctx context.Context, dir, version string) error {
	return New(dir, version).Run(ctx, &mcp.StdioTransport{})
}

type handlers struct {
	dir string
}

// read loads the state of the repository containing worktree, or the
// server's own directory when worktree is empty.
func (h *handlers) read(ctx context.Context, worktree string) (state.State, error) {
	dir := h.dir
	if worktree != "" {
		if !filepath.IsAbs(worktree) {
			return state.State{}, fmt.Errorf("worktree must be an absolute path, got %q", worktree)
		}
		dir = existingDir(worktree)
	}
	repo, err := gitx.Open(ctx, dir)
	if err != nil {
		return state.State{}, err
	}
	st, err := state.NewStore(repo.StateDir()).Read()
	if errors.Is(err, fs.ErrNotExist) {
		return state.State{}, errors.New("no results yet: no crosscheck watch has run in this repository")
	}
	return st, err
}

// existingDir returns p, or its nearest ancestor that is a directory, so a
// path to a file or to something not yet created still locates the
// repository.
func existingDir(p string) string {
	for {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		p = parent
	}
}

func (h *handlers) status(ctx context.Context, _ *mcp.CallToolRequest, in StatusInput) (*mcp.CallToolResult, StatusOutput, error) {
	st, err := h.read(ctx, in.Worktree)
	if err != nil {
		return nil, StatusOutput{}, err
	}
	cells := st.Cells
	if in.Worktree != "" {
		cells = nil
		if w, ok := st.WorktreeAt(in.Worktree); ok {
			cells = st.CellsFor(w.ID)
		}
	}
	if cells == nil {
		cells = []state.Cell{}
	}
	return nil, StatusOutput{Base: st.Base, AllIn: st.AllIn, Cells: cells, UpdatedAt: st.UpdatedAt}, nil
}

// brief returns the newest brief without touching the hooks' delivered
// markers.
func (h *handlers) brief(ctx context.Context, _ *mcp.CallToolRequest, in BriefInput) (*mcp.CallToolResult, BriefOutput, error) {
	if in.Worktree == "" {
		return nil, BriefOutput{}, errors.New("worktree is required")
	}
	st, err := h.read(ctx, in.Worktree)
	if err != nil {
		return nil, BriefOutput{}, err
	}
	if w, ok := st.WorktreeAt(in.Worktree); ok {
		if b, ok := st.LatestBrief(w.ID); ok {
			return nil, BriefOutput{Found: true, Brief: state.Sanitize(b.Text), CreatedAt: b.CreatedAt.UTC().Format(time.RFC3339)}, nil
		}
	}
	return nil, BriefOutput{}, nil
}
