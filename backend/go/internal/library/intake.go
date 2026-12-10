package library

import (
	"errors"
	"time"
)

// ScanCompleted is the last_scan_status of a scan that finished successfully.
const ScanCompleted = "completed"

// ErrIntakeRequiresSuccessfulScan refuses turning an intake switch on while the
// library's most recent scan did not succeed (or never ran), so the first scan
// can never trigger intake (ADR 0021).
var ErrIntakeRequiresSuccessfulScan = errors.New("intake requires the library's most recent scan to have succeeded")

// Intake is the per-library automation configuration (ADR 0021): one switch per
// intake step, both off by default. EnabledAt is nil while both are off, else
// the moment the first switch turned on; turning the second on keeps it.
type Intake struct {
	MetadataRefresh bool
	Rename          bool
	EnabledAt       *time.Time
}

// SetIntake applies the switches the caller sent and leaves nil ones as they
// are. Turning a switch on is refused unless the last scan completed; turning
// one off is always allowed. The read-then-write is not atomic against a
// concurrent scan finishing; shortcut: single-user app, tighten if scans ever
// start flipping the row mid-request.
func (s *Service) SetIntake(id string, metadataRefresh, rename *bool) error {
	lib, err := s.store.GetLibrary(id)
	if err != nil {
		return err
	}
	next := lib.Intake
	if metadataRefresh != nil {
		next.MetadataRefresh = *metadataRefresh
	}
	if rename != nil {
		next.Rename = *rename
	}
	turnedOn := (next.MetadataRefresh && !lib.Intake.MetadataRefresh) || (next.Rename && !lib.Intake.Rename)
	if turnedOn && lib.LastScanStatus != ScanCompleted {
		return ErrIntakeRequiresSuccessfulScan
	}
	switch {
	case !next.MetadataRefresh && !next.Rename:
		next.EnabledAt = nil
	case next.EnabledAt == nil:
		now := time.Now()
		next.EnabledAt = &now
	}
	return s.store.UpdateLibraryIntake(id, next)
}
