// Package engine watches agent worktrees, merges their snapshots, schedules
// checks in lanes, attributes failures, writes briefs and lands branches.
//
// One scheduler goroutine owns all engine state. Watchers and check workers
// send it messages; nothing else mutates engine state.
package engine
