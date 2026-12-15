package intake

import (
	"context"
	"sync"
	"time"
)

// Service runs and records intake runs. Runs live for the lifetime of the
// context given to NewService.
type Service struct {
	// OnRunChanged signals a saved start, Workset replacement or terminal summary. Set before dispatch.
	OnRunChanged func(libraryID string)

	ctx      context.Context
	store    Store
	worksets Worksets
	poll     time.Duration

	mu      sync.Mutex
	active  map[string]bool // libraries with a run in flight
	closing bool            // set by Wait; no run starts after it
	wg      sync.WaitGroup
}

// NewService creates the intake service; ctx ends every run it started.
func NewService(ctx context.Context, store Store, worksets Worksets) *Service {
	return &Service{
		ctx: ctx, store: store, worksets: worksets,
		poll: 500 * time.Millisecond, active: map[string]bool{},
	}
}
