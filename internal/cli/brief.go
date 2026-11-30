package cli

import (
	"context"
	"encoding/json"
	"time"
)

// briefJSON is the output of brief --json (SPEC §4.1).
type briefJSON struct {
	Found     bool   `json:"found"`
	Brief     string `json:"brief"`
	CreatedAt string `json:"created_at"`
}

func runBrief(ctx context.Context, e *env, args []string) int {
	flags := newFlagSet(e, "brief", "brief --worktree PATH [--json]")
	wtPath := flags.String("worktree", "", "the agent worktree containing `PATH`")
	asJSON := flags.Bool("json", false, "print {found, brief, created_at} as JSON")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return flagExit(err)
	}
	if len(pos) > 0 || *wtPath == "" {
		return usageError(e, flags, "brief needs --worktree PATH and no other arguments")
	}
	st, _, missing, err := e.readState(ctx)
	if err != nil {
		return e.fail(err)
	}
	var out briefJSON
	if !missing {
		if w, ok := st.WorktreeAt(e.abs(*wtPath)); ok {
			if b, ok := st.LatestBrief(w.ID); ok {
				out = briefJSON{Found: true, Brief: b.Text, CreatedAt: b.CreatedAt.UTC().Format(time.RFC3339)}
			}
		}
	}
	if *asJSON {
		data, err := json.Marshal(out)
		if err != nil {
			return e.fail(err)
		}
		fprintf(e.io.Out, "%s\n", data)
		return exitOK
	}
	if !out.Found {
		fprintf(e.io.Err, "crosscheck: no brief for %s\n", e.abs(*wtPath))
		return exitFailure
	}
	fprintf(e.io.Out, "%s\n", out.Brief)
	return exitOK
}
