// Package scan coordinates one library scan, from admission through batch
// settlement and release to intake dispatch. Callers supply the manual stream
// or the scheduler's per-attempt eligibility checks. Inventory owns observation,
// session conflicts and the committed result.
package scan

import (
	"context"

	"github.com/Clementine33/preen/backend/internal/inventory"
)

type Scanner interface {
	AdmitLibraryScan(root string) (func(), error)
	Scan(context.Context, inventory.Request, func(inventory.Event)) (inventory.Result, error)
}

type Target struct{ LibraryID, RootPath string }

// Snapshot takes the current dirty directories for a manual scan after admission.
type Snapshot func(id string) (dirty []string, finish func(error))

// Stream observes a manual scan synchronously. Start owns reporting its own
// failure. End receives the scan outcome after the snapshot has been settled.
type Stream struct {
	Start    func() error
	Progress func(inventory.Event)
	End      func(inventory.Result, error)
}

// Manual returns only admission errors. Once admitted, Stream owns the response.
type Manual func(ctx context.Context, target Target, full bool, stream Stream) error

// Batch carries a snapshot and its live eligibility check. A nil Selected
// means the entire library. Finish settles a taken batch even if preparation fails.
type Batch struct {
	Dirty, Selected []string
	Check           func() error
	Finish          func(error)
}

// Prepare runs after admission, before any observation.
type Prepare func() (Batch, error)

type Service struct {
	scanner  Scanner
	dispatch func(string)
}

func New(scanner Scanner, dispatch func(string)) *Service {
	return &Service{scanner: scanner, dispatch: dispatch}
}
