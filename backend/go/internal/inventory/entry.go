package inventory

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/librarypath"
)

// Request is one scan of a library root (or of a member directory inside it).
// The RootPath is the exact path to scan; the LibraryID is the library row the
// outcome is recorded on.
type Request struct {
	LibraryID string
	RootPath  string
	Full      bool // Bypass directory reuse for an explicit Full Rescan.
	// DirtyDirectories are library-relative directories known to have changed
	// ("" is the root); they are re-observed instead of reused. Internal only.
	DirtyDirectories []string
	// Automatic marks an Automatic Scan: the media-facts backfill its merge
	// triggers stays inside this library's root (ADR 0022). Internal only.
	Automatic bool
	// BeforeStat rechecks automatic scan eligibility after the blocking root query.
	BeforeStat func() error
	// SelectedRoots narrows the scan to these library-relative directories,
	// merged as a selected range; nil scans the whole library and an explicit
	// empty list is rejected. Internal only.
	SelectedRoots []string
}

// Event is emitted during a scan. Type is one of started|progress|completed
// (plus error on failure).
type Event struct {
	Type         string
	Stage        string
	FilesScanned int
	DirsScanned  int
	// The binding classifications of a completed full scan: how many of the
	// library's directories outside any work that named more than one work number.
	DirsWithMultipleNumbers int
	ExampleDirs             []string
	ExamplesTruncated       bool
	ScanID                  string
	Message                 string
}

// Result is the output of one scan.
type Result struct {
	IntakeEnrolled          int // Copies newly enrolled by this scan, independent of the ledger balance.
	ScanID                  string
	RootPath                string
	FilesScanned            int
	DirsWithMultipleNumbers int
	ExampleDirs             []string
	ExamplesTruncated       bool
	Unaddressable           int
}

// ErrorKind values for Error.Kind, used to map to HTTP status codes.
const (
	ErrKindInvalidArgument = "invalid_argument"
	ErrKindInternal        = "internal"
	ErrKindConflict        = "conflict"
)

// Error is a scan-level error carrying the stable code the HTTP layer maps.
type Error struct {
	Kind    string
	Code    string
	Message string
	Cause   error
}

// NewError creates a scan-level error.
func NewError(kind, code, message string, cause error) *Error {
	return &Error{Kind: kind, Code: code, Message: message, Cause: cause}
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return e.Kind + ": " + e.Message + ": " + e.Cause.Error()
	}
	return e.Kind + ": " + e.Message
}

// Unwrap returns the underlying cause.
func (e *Error) Unwrap() error { return e.Cause }

// AsError extracts an *Error from an error chain.
func AsError(err error) (*Error, bool) {
	if e, ok := errors.AsType[*Error](err); ok {
		return e, true
	}
	return nil, false
}

// Store is the storage the scanning entry needs beyond staging: whether an
// execution is running against a root right now. The plan executions live in
// the database and outlive any single request, so the entry asks rather than
// tracks them.
type Store interface {
	// CheckScanRoot rejects overlapping library roots before traversal or admission.
	CheckScanRoot(rootPath string) error
	HasActiveExecutionForRoot(rootPath string) (bool, error)
	HasActiveGenerationForRoot(rootPath string) (bool, error)
	HasActiveScanForRoot(rootPath string) (bool, error)
	HasActiveRenameExecutionForRoot(rootPath string) (bool, error)
}

// RecordScanState records the outcome of a scan on the library row. The fact
// belongs to the library and the scan that produced it belongs here, so it
// crosses as a one-method seam the library module implements.
type RecordScanState func(libraryID, status, message string, at time.Time) error

// Service is the shared entry for manual and automatic scans. Admission is a separate,
// explicit step: it must happen before the response is committed, so a refusal
// is still a JSON envelope rather than an error inside a stream that already
// started (ADR 0002).
type Service interface {
	// AdmitLibraryScan takes the admission slot for a full library scan. It
	// answers the execution conflict first: a scan rewrites the inventory a
	// running execution validates against.
	AdmitLibraryScan(rootPath string) (func(), error)

	// AdmitMemberRefresh atomically excludes queued/running directory rename
	// executions of this library while the member inventory is refreshed.
	AdmitMemberRefresh(rootPath string) (func(), error)

	// Scan validates the root, streams started/progress/completed events via
	// emit, records the outcome on the library row, and returns the result. On
	// failure it returns a typed *Error where applicable.
	Scan(ctx context.Context, req Request, emit func(Event)) (Result, error)

	// RefreshMember re-scans one member directory into the stored inventory. It
	// takes no admission: it is called by paths that already hold the slot.
	RefreshMember(ctx context.Context, folderPath, rootPath string) error
}

// service is the scanning entry.
type service struct {
	pipeline *Pipeline
	store    Store
	gate     *admission.Gate
	record   RecordScanState
}

// NewService creates the scanning entry. gate is the process-wide admission
// control; a nil gate means this process has no file management wired, which
// is the state every test server starts in. record writes the outcome back to
// the library row.
func NewService(pipeline *Pipeline, store Store, gate *admission.Gate, record RecordScanState) Service {
	return &service{pipeline: pipeline, store: store, gate: gate, record: record}
}

// beginScan checks database admission and registers a scan in one gate section.
func (s *service) beginScan(check func() error) (func(), error) {
	if s.gate == nil {
		if err := check(); err != nil {
			return nil, err
		}
		return func() {}, nil
	}
	return s.gate.BeginScanChecked(check)
}

// AdmitLibraryScan excludes every execution, queued or running planning and
// other scan session of this library, in that order. Two scans that both pass
// here are still exclusive: session creation refuses the second with
// SCAN_IN_PROGRESS.
func (s *service) AdmitLibraryScan(rootPath string) (func(), error) {
	return s.beginScan(func() error {
		if err := s.checkExecution(s.store.HasActiveExecutionForRoot, rootPath); err != nil {
			return err
		}
		if err := s.checkActive(
			s.store.HasActiveGenerationForRoot, rootPath, "GENERATION_IN_PROGRESS",
			"wait for the library's planning to finish before scanning",
		); err != nil {
			return err
		}
		return s.checkActive(
			s.store.HasActiveScanForRoot, rootPath, "SCAN_IN_PROGRESS", "the library is already being scanned",
		)
	})
}

func (s *service) checkActive(check func(string) (bool, error), root, code, message string) error {
	active, err := check(root)
	if err != nil {
		return NewError(ErrKindInternal, "INTERNAL", "failed to check active tasks", err)
	}
	if active {
		return NewError(ErrKindConflict, code, message, nil)
	}
	return nil
}

// AdmitMemberRefresh excludes directory rename, leaving other tasks unchanged.
func (s *service) AdmitMemberRefresh(rootPath string) (func(), error) {
	return s.beginScan(func() error { return s.checkExecution(s.store.HasActiveRenameExecutionForRoot, rootPath) })
}

func (s *service) checkExecution(check func(string) (bool, error), root string) error {
	if err := s.store.CheckScanRoot(root); err != nil {
		return err
	}
	active, err := check(root)
	if err != nil {
		return NewError(ErrKindInternal, "INTERNAL", "failed to check active executions", err)
	}
	if active {
		return NewError(
			ErrKindConflict,
			"EXECUTION_IN_PROGRESS",
			"cancel or wait for the active execution before scanning",
			nil,
		)
	}
	return nil
}

// Scan validates the root, runs the pipeline and records the outcome on the
// library row. A canceled scan and a failed scan are both recorded, because
// the library's last-scan state is what the workbench shows.
func (s *service) Scan(ctx context.Context, req Request, emit func(Event)) (Result, error) {
	if emit == nil {
		emit = func(Event) {}
	}

	if req.RootPath == "" {
		return s.fail(req, NewError(ErrKindInvalidArgument, "ROOT_PATH_REQUIRED", "root_path is required", nil), emit)
	}
	folders, selectedErr := selectedFolders(req)
	if selectedErr != nil {
		return s.fail(req, selectedErr, emit)
	}

	if err := s.store.CheckScanRoot(req.RootPath); err != nil {
		scanErr, ok := AsError(err)
		if !ok {
			scanErr = NewError(ErrKindInternal, "INTERNAL", "failed to check library roots", err)
		}
		return s.fail(req, scanErr, emit)
	}

	if err := ctx.Err(); err != nil {
		return s.canceled(req, emit, err)
	}

	if req.BeforeStat != nil {
		if err := req.BeforeStat(); err != nil {
			return s.canceled(req, emit, err)
		}
	}

	// Classify validation failures so a missing root, a non-directory root,
	// and an inaccessible root (e.g. EACCES) are not conflated, and report each
	// as a terminal `error` event per the scan lifecycle contract.
	fi, statErr := os.Stat(req.RootPath)
	var validationErr *Error
	switch {
	case statErr != nil && os.IsNotExist(statErr):
		validationErr = NewError(
			ErrKindInvalidArgument,
			"ROOT_PATH_NOT_FOUND",
			fmt.Sprintf("root_path not found: %s", req.RootPath),
			statErr,
		)
	case statErr != nil:
		validationErr = NewError(
			ErrKindInternal,
			"ROOT_PATH_STAT_FAILED",
			fmt.Sprintf("failed to access root_path: %s", req.RootPath),
			statErr,
		)
	case !fi.IsDir():
		validationErr = NewError(
			ErrKindInvalidArgument,
			"ROOT_PATH_NOT_DIRECTORY",
			fmt.Sprintf("root_path is not a directory: %s", req.RootPath),
			nil,
		)
	}
	if validationErr != nil {
		return s.fail(req, validationErr, emit)
	}

	emit(Event{Type: "started", Stage: "scan", Message: fmt.Sprintf("Scanning %s", req.RootPath)})

	var lastProgress Progress
	// The request's library id must reach the merge: the binding reconciliation
	// only runs for a full scan that names its library (ADR 0009), and
	// dropping it here leaves the catalog with no works ever bound.
	opts := []ScanOption{WithLibrary(req.LibraryID), WithProgress(func(p Progress) {
		lastProgress = p
		emit(Event{Type: "progress", Stage: "scan", FilesScanned: p.FilesScanned, DirsScanned: p.DirsScanned})
	})}
	scanID, err := s.runPipeline(ctx, req, folders, opts)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return s.canceled(req, emit, err)
		}
		scanErr := ScanFailure(err)
		if scanErr.Code == "SCAN_IN_PROGRESS" {
			// Another scan opened its session first, so the row keeps that scan's state.
			emit(Event{Type: "error", Stage: "scan", Message: scanErr.Message})
			return Result{}, scanErr
		}
		return s.fail(req, scanErr, emit)
	}

	s.recordOutcome(req, "completed", "")
	emit(Event{
		Type:         "completed",
		Stage:        "scan",
		FilesScanned: lastProgress.FilesScanned,
		DirsScanned:  lastProgress.DirsScanned,
		ScanID:       scanID,
		Message:      fmt.Sprintf("Scan completed (scan ID: %s)", scanID),
	})

	return Result{
		ScanID:                  scanID,
		RootPath:                req.RootPath,
		IntakeEnrolled:          lastProgress.IntakeEnrolled,
		FilesScanned:            lastProgress.FilesScanned,
		DirsWithMultipleNumbers: lastProgress.DirsWithMultipleNumbers,
		ExampleDirs:             lastProgress.ExampleDirs,
		ExamplesTruncated:       lastProgress.ExamplesTruncated,
		Unaddressable:           lastProgress.Unaddressable,
	}, nil
}

// runPipeline scans the selected folders, or the whole library when folders is nil.
func (s *service) runPipeline(ctx context.Context, req Request, folders []string, opts []ScanOption) (string, error) {
	if req.Full {
		opts = append(opts, WithFullScan())
	}
	if req.DirtyDirectories != nil {
		opts = append(opts, WithDirtyDirectories(req.DirtyDirectories))
	}
	if req.Automatic {
		opts = append(opts, WithAutomatic())
	}
	if folders != nil {
		return s.pipeline.ScanFoldersCtx(ctx, folders, req.RootPath, DefaultScanWorkers, opts...)
	}
	return s.pipeline.ScanRootCtx(ctx, req.RootPath, opts...)
}

// selectedFolders resolves a selected range; nil means the whole library.
func selectedFolders(req Request) ([]string, *Error) {
	if req.SelectedRoots == nil {
		return nil, nil
	}
	if len(req.SelectedRoots) == 0 {
		return nil, NewError(ErrKindInvalidArgument, "SELECTED_ROOTS_EMPTY", "selected range is empty", nil)
	}
	folders := make([]string, 0, len(req.SelectedRoots))
	for _, dir := range req.SelectedRoots {
		rel, ok := librarypath.RelPath(dir)
		if !ok {
			return nil, NewError(ErrKindInvalidArgument, "PATH_INVALID", "selected root is not library-relative", nil)
		}
		folders = append(folders, librarypath.JoinRel(req.RootPath, rel))
	}
	return folders, nil
}

// ScanFailure classifies failures from scope resolution and the scan pipeline.
func ScanFailure(err error) *Error {
	if e, ok := AsError(err); ok {
		return e
	}
	return NewError(ErrKindInternal, "SCAN_FAILED", fmt.Sprintf("Scan failed: %v", err), err)
}

func (s *service) canceled(req Request, emit func(Event), err error) (Result, error) {
	s.recordOutcome(req, "canceled", "")
	emit(Event{Type: "error", Stage: "scan", Message: "scan canceled"})
	return Result{}, err
}

// fail emits the terminal error event and records the outcome.
func (s *service) fail(req Request, err *Error, emit func(Event)) (Result, error) {
	s.recordOutcome(req, "failed", err.Message)
	emit(Event{Type: "error", Stage: "scan", Message: err.Message})
	return Result{}, err
}

// recordOutcome writes what the library row shows about this scan. A recording
// failure is reported rather than swallowed: the scan's own result is already
// decided, but the row the workbench reads must not silently keep a stale one.
func (s *service) recordOutcome(req Request, status, message string) {
	if s.record == nil || req.LibraryID == "" {
		return
	}
	if err := s.record(req.LibraryID, status, message, time.Now()); err != nil {
		slog.Error("scan outcome recording failed", "library_id", req.LibraryID, "err", err)
	}
}
