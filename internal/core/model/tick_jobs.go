package model

import "context"

// TickJob is work Core or a Module does at every tick, every 5 minutes.
type TickJob interface {
	// RunAtTick fails the tick on an error, and the scheduler retries it.
	RunAtTick(ctx context.Context) error
}
