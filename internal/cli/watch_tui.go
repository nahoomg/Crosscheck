package cli

import (
	"context"
	"os"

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
	err := tui.Run(ctx, eng, tui.Options{NoColor: os.Getenv("NO_COLOR") != ""})
	cancel()
	if engErr := <-done; err == nil {
		err = engErr
	}
	if err != nil {
		return e.fail(err)
	}
	return exitOK
}
