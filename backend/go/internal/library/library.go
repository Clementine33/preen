// Package library owns media libraries: the entries a user creates, the rules for
// disjoint roots, the rules a deletion must satisfy, and the derivation of directory
// identity. The observed inventory a library browses belongs to package
// inventory. This package owns the library row and publishes committed edits
// to the automatic scan scheduler (ADR 0001, ADR 0003).
//
// It also owns the per-library intake switches and the Intake Ledger's read
// and ignore use cases (ADR 0021); the scan merge writes the ledger rows.
//
// Storage arrives as a consumer-defined port (Store) implemented by the SQLite
// adapter; admission arrives as the process-wide gate, because a deletion
// takes the same slot as direct file management (ADR 0002).
package library

import (
	"sync"
	"time"

	"github.com/Clementine33/preen/backend/internal/admission"
)

// Library represents a user-facing music library.
type Library struct {
	ID             string
	Name           string
	RootPath       string
	StorageClass   StorageClass
	Remote         bool
	AutoScan       bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
	LastScanAt     *time.Time
	LastScanStatus string
	LastScanError  string
	Intake         Intake
}

// Service applies the library use cases.
type Service struct {
	// OnChange receives the committed row, or nil after deletion.
	// It runs synchronously under the write lock and must not reenter configuration writes.
	OnChange      func(string, *Library)
	writes        sync.Mutex // Publish configuration changes in commit order.
	store         Store
	gate          *admission.Gate
	inventory     InventoryReader
	resolveMember ResolveMember
}

// NewService creates the library service. gate is the process-wide admission
// control; a nil gate means this process has no direct file management wired,
// which is the state every test server starts in. inventory is the read side
// the overview and the member trees browse through, resolveMember the disk
// check the member resolution applies.
func NewService(
	store Store,
	gate *admission.Gate,
	inventory InventoryReader,
	resolveMember ResolveMember,
) *Service {
	return &Service{store: store, gate: gate, inventory: inventory, resolveMember: resolveMember}
}

// beginManual takes the direct-file-management slot for a use case that
// rewrites library paths without writing files itself. The returned release
// must be called exactly once.
func (s *Service) beginManual() (func(), error) {
	if s.gate == nil {
		return func() {}, nil
	}
	return s.gate.BeginManual()
}
