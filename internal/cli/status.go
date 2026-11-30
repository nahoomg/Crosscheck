package cli

import (
	"context"
	"encoding/json"

	"github.com/nahoomg/crosscheck/internal/state"
)

func runStatus(ctx context.Context, e *env, args []string) int {
	flags := newFlagSet(e, "status", "status [--json] [--worktree PATH]")
	asJSON := flags.Bool("json", false, "print the state file as JSON")
	wtPath := flags.String("worktree", "", "show only the cells of the agent worktree containing `PATH`")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return flagExit(err)
	}
	if len(pos) > 0 {
		return usageError(e, flags, "status takes no arguments")
	}
	st, missing, err := e.readState(ctx)
	if err != nil {
		return e.fail(err)
	}
	if missing {
		fprintf(e.io.Err, "crosscheck: no results yet; run crosscheck watch\n")
		return exitFailure
	}
	var focus *state.Worktree
	if *wtPath != "" {
		w, ok := st.WorktreeAt(e.abs(*wtPath))
		if !ok {
			fprintf(e.io.Err, "crosscheck: %s isn't an agent worktree in the latest results\n", e.abs(*wtPath))
			return exitFailure
		}
		focus = &w
		st.Cells = st.CellsFor(w.ID)
		st.Briefs = st.BriefsAfter(w.ID, 0)
	}
	if *asJSON {
		enc := json.NewEncoder(e.io.Out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(st); err != nil {
			return e.fail(err)
		}
		return exitOK
	}
	if focus != nil {
		fprintf(e.io.Out, "%s", renderWorktreeStatus(st, *focus))
	} else {
		fprintf(e.io.Out, "%s", renderStatus(st))
	}
	return exitOK
}
