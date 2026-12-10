package library

import "time"

// Store is the library storage this package needs: exactly the operations the
// use cases below call, no per-table repository and no read the library does
// not make. The SQLite adapter satisfies it with its one concrete Repository.
type Store interface {
	LedgerStore
	// CreateLibrary atomically checks disjoint root ownership and inserts a library.
	CreateLibrary(name, rootPath string) (*Library, error)
	// ListLibraries returns every library, newest first.
	ListLibraries() ([]*Library, error)
	// GetLibrary loads one library by id.
	GetLibrary(id string) (*Library, error)
	// UpdateLibrary applies a partial name and storage-class edit; the root is fixed at creation.
	UpdateLibrary(id string, name *string, storageClass *StorageClass) (*Library, error)
	// UpdateLibraryIntake stores the intake switches and their enabled-at time.
	UpdateLibraryIntake(id string, intake Intake) error
	// DeleteLibrary removes the library and hides its record and sessions atomically.
	DeleteLibrary(id string) error
	// UpdateLibraryScanState records the outcome of a scan of this library.
	UpdateLibraryScanState(libraryID, status, message string, at time.Time) error
}
