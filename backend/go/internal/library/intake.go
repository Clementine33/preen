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
