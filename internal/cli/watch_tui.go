package cli

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/nahoomg/crosscheck/internal/engine"
	"github.com/nahoomg/crosscheck/internal/tui"
)

// watchTUI runs the engine behind the dashboard until the user quits. The
// engine logs to crosscheck.log, never to the terminal the dashboard owns.
func watchTUI(ctx context.Context, e *env, eng *engine.Engine) int {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- eng.Run(ctx) }()
	err := tui.Run(ctx, tuiEngine{eng}, tui.Options{NoColor: os.Getenv("NO_COLOR") != ""})
	cancel()
	if engErr := <-done; err == nil {
		err = engErr
	}
	if err != nil {
		return e.fail(err)
	}
	return exitOK
}

// tuiEngine adapts the engine to the dashboard, which knows nothing of
// engine types: landing returns the line to show.
type tuiEngine struct{ *engine.Engine }

func (t tuiEngine) Land(ctx context.Context, path string) (string, error) {
	res, err := t.Engine.Land(ctx, path, false)
	if err != nil {
		return "", errors.New(strings.ReplaceAll(landFailure(err, res), "\n", " "))
	}
	line := landSuccess(res)
	if len(res.Notes) > 0 {
		line += " · " + strings.Join(res.Notes, " · ")
	}
	return line, nil
}
