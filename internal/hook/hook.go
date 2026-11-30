// Package hook implements the Claude Code hooks (SPEC §4.3). A hook reads a
// JSON payload on stdin and writes at most one JSON line on stdout. It never
// fails and never writes to stderr; problems go to the repository's log
// file, so Crosscheck can never break an agent's session.
package hook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nahoomg/crosscheck/internal/gitx"
	"github.com/nahoomg/crosscheck/internal/state"
)

const (
	// maxPayload bounds what a hook reads: tool inputs can carry whole files.
	maxPayload = 32 << 20
	// maxBriefs is how many undelivered briefs one call delivers.
	maxBriefs = 3
)

// payload holds the fields Crosscheck uses; the rest are ignored.
type payload struct {
	Cwd            string          `json:"cwd"`
	ToolInput      json.RawMessage `json:"tool_input"`
	StopHookActive bool            `json:"stop_hook_active"`
}

// filePath returns tool_input.file_path when there is one.
func (p payload) filePath() string {
	var in struct {
		FilePath string `json:"file_path"`
	}
	if json.Unmarshal(p.ToolInput, &in) != nil {
		return ""
	}
	return in.FilePath
}

func readPayload(in io.Reader) (payload, error) {
	data, err := io.ReadAll(io.LimitReader(in, maxPayload+1))
	if err != nil {
		return payload{}, err
	}
	if len(data) > maxPayload {
		return payload{}, errors.New("payload too large")
	}
	var p payload
	if err := json.Unmarshal(data, &p); err != nil {
		return payload{}, err
	}
	return p, nil
}

// call is one hook invocation against one repository.
type call struct {
	store *state.Store
	dir   string
}

// open locates the repository containing cwd.
func open(ctx context.Context, cwd string) (*call, error) {
	if cwd == "" {
		return nil, errors.New("payload has no cwd")
	}
	repo, err := gitx.Open(ctx, cwd)
	if err != nil {
		return nil, err
	}
	return &call{store: state.NewStore(repo.StateDir()), dir: repo.StateDir()}, nil
}

// logError appends to <git-common-dir>/crosscheck/crosscheck.log, but only
// when the state directory already exists: a hook never creates it.
func (c *call) logError(hook string, err error) {
	f, ferr := os.OpenFile(filepath.Join(c.dir, "crosscheck.log"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if ferr != nil {
		return
	}
	defer func() { _ = f.Close() }()
	slog.New(slog.NewTextHandler(f, nil)).Warn("hook failed", "hook", hook, "err", err)
}

// guard keeps a bug from breaking the agent's session: a panic ends the hook
// quietly instead of crashing with output on stderr.
func guard() { _ = recover() }

// PostToolUse delivers the agent's undelivered briefs (SPEC §4.3): at most
// the 3 newest, oldest first, as additionalContext. It then records the
// newest delivered seq, so the same briefs are never delivered twice.
func PostToolUse(ctx context.Context, in io.Reader, out io.Writer) {
	defer guard()
	p, err := readPayload(in)
	if err != nil {
		return
	}
	c, err := open(ctx, p.Cwd)
	if err != nil {
		return
	}
	if err := c.postToolUse(p, out); err != nil {
		c.logError("post-tool-use", err)
	}
}

func (c *call) postToolUse(p payload, out io.Writer) error {
	st, err := c.store.Read()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	target := p.filePath()
	switch {
	case target == "":
		target = p.Cwd
	case !filepath.IsAbs(target):
		target = filepath.Join(p.Cwd, target)
	}
	w, ok := st.WorktreeAt(target)
	if !ok {
		return nil
	}
	delivered, err := c.store.ReadDelivered(w.ID)
	if err != nil {
		c.logError("post-tool-use", err)
		delivered = 0
	}
	briefs := st.BriefsAfter(w.ID, delivered)
	if len(briefs) == 0 {
		return nil
	}
	slices.SortFunc(briefs, func(a, b state.Brief) int { return a.Seq - b.Seq })
	if len(briefs) > maxBriefs {
		briefs = briefs[len(briefs)-maxBriefs:]
	}
	texts := make([]string, len(briefs))
	for i, b := range briefs {
		texts[i] = state.Sanitize(b.Text)
	}
	var o struct {
		HookSpecificOutput struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	o.HookSpecificOutput.HookEventName = "PostToolUse"
	o.HookSpecificOutput.AdditionalContext = strings.Join(texts, "\n\n")
	if err := writeJSON(out, o); err != nil {
		return err
	}
	return c.store.WriteDelivered(w.ID, briefs[len(briefs)-1].Seq)
}

// Stop blocks the end of the agent's turn while its worktree has a failing
// cell (SPEC §4.3). It does so only with block set, and never when the
// payload says a Stop hook already blocked this turn (stop_hook_active), so
// the agent can't loop. Otherwise it prints nothing.
func Stop(ctx context.Context, in io.Reader, out io.Writer, block bool) {
	defer guard()
	p, err := readPayload(in)
	if err != nil || !block || p.StopHookActive {
		return
	}
	c, err := open(ctx, p.Cwd)
	if err != nil {
		return
	}
	if err := c.stop(p, out); err != nil {
		c.logError("stop", err)
	}
}

func (c *call) stop(p payload, out io.Writer) error {
	st, err := c.store.Read()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	w, ok := st.WorktreeAt(p.Cwd)
	if !ok {
		return nil
	}
	var parts []string
	for _, cell := range st.CellsFor(w.ID) {
		if cell.Failing() {
			parts = append(parts, describe(st, cell, w.ID))
		}
	}
	if len(parts) == 0 {
		return nil
	}
	reason := fmt.Sprintf("Crosscheck: branch %s %s. Details are available from: crosscheck brief --worktree %s",
		w.Label(), strings.Join(parts, "; "), w.Path)
	return writeJSON(out, struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}{"block", state.Truncate(state.Sanitize(reason), state.MaxBriefChars)})
}

// describe states what a failing cell means for agent id.
func describe(st state.State, c state.Cell, id string) string {
	other := "branch " + st.Label(c.Other(id))
	if c.IsBase() {
		other = st.Base.Name
	}
	if c.Kind == state.KindTextConflict {
		return "has a text conflict with " + other
	}
	return "fails the project check when merged with " + other
}

// writeJSON writes v as one line, without escaping <, > and &.
func writeJSON(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("writing hook output: %w", err)
	}
	return nil
}
