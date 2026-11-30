package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/nahoomg/crosscheck/internal/config"
)

func runInit(ctx context.Context, e *env, args []string) int {
	flags := newFlagSet(e, "init", "init [--force]")
	force := flags.Bool("force", false, "overwrite an existing "+config.FileName)
	pos, err := parseArgs(flags, args)
	if err != nil {
		return flagExit(err)
	}
	if len(pos) > 0 {
		return usageError(e, flags, "init takes no arguments")
	}
	repo, err := e.openRepo(ctx)
	if err != nil {
		return e.fail(err)
	}
	path := filepath.Join(repo.TopLevel(), config.FileName)
	if !*force {
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			fprintf(e.io.Err, "crosscheck: %s already exists; use --force to overwrite it\n", path)
			return exitFailure
		}
	}
	d := config.Detect(repo.TopLevel())
	d.Config.Base = repo.DetectBase(ctx)
	// The file is committed and read by collaborators' tools, so it's 0644.
	if err := os.WriteFile(path, config.Render(d.Config), 0o644); err != nil { //nolint:gosec // see above
		return e.fail(err)
	}
	if d.Warning != "" {
		fprintf(e.io.Err, "warning: %s\n", d.Warning)
	}
	stack := d.Stack
	if stack == "" {
		stack = "nothing"
	}
	fprintf(e.io.Out, "wrote %s (detected: %s)\n", config.FileName, stack)
	fprintf(e.io.Out, "next: run crosscheck watch, and connect your agents with crosscheck hooks print\n")
	return exitOK
}
