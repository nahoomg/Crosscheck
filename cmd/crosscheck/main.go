// Command crosscheck checks that the work of coding agents in separate git
// worktrees still merges and passes the project's check, and lands finished
// branches only when the merge is green.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/nahoomg/crosscheck/internal/cli"
)

// Set by the release build with -ldflags.
var version, commit, date = "dev", "none", "unknown"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Run(ctx, os.Args[1:],
		cli.IO{In: os.Stdin, Out: os.Stdout, Err: os.Stderr},
		cli.BuildInfo{Version: version, Commit: commit, Date: date})
	stop()
	os.Exit(code)
}
