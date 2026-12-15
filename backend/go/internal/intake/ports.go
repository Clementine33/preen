package intake

import (
	"context"
	"time"

	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/works/coverdelivery"
	"github.com/Clementine33/preen/backend/internal/workset"
)

// Candidate is one unfinished ledger copy: the copy and its library-relative
// directory, which names the Workset member that stands for it.
type Candidate struct {
	CopyID  string
	RelPath string
}

// Settlement is the ledger change one run makes for one copy: the row is
// deleted when Done, else it is set to State with the step and reason.
type Settlement struct {
	CopyID     string
	Done       bool
	State      string // library.IntakePending or library.IntakeAttention
	Step       string
	ReasonCode string
}

// Store is the storage a run reads and writes: the library, its ledger and the
// latest-run summary.
type Store interface {
	GetLibrary(id string) (*library.Library, error)
	// IntakeCandidates lists every pending and attention copy of the library.
	IntakeCandidates(libraryID string) ([]Candidate, error)
	// SettleIntake applies the settlements in one transaction; a row that is
	// already gone (ignored meanwhile) is skipped.
	SettleIntake(libraryID string, settlements []Settlement) error
	// CoverReport counts the cover deliveries one execution queued by status.
	CoverReport(ctx context.Context, executionID string) (coverdelivery.Report, error)
	// SaveIntakeRun reports whether it wrote the summary. A deleted library returns false, nil.
	SaveIntakeRun(run Run) (bool, error)
	// GetIntakeRun returns the library's summary, nil when it has none.
	GetIntakeRun(libraryID string) (*Run, error)
	// InterruptIntakeRuns marks every summary still running as interrupted and,
	// in the same transaction, sets that library's attention rows back to pending
	// with step and reason cleared: an interrupted run settled nothing.
	InterruptIntakeRuns(finishedAt time.Time) (int, error)
}

// Worksets is the part of the Workset service a run drives.
type Worksets interface {
	GetCurrentWorkset(ctx context.Context, libraryID, operationType string) (*workset.WorksetView, error)
	CreateCurrentWorkset(ctx context.Context, req workset.CreateCurrentRequest) (*workset.CreateCurrentResult, error)
	GetDraft(ctx context.Context, worksetID, operationType string) (*workset.Draft, error)
	SaveDraft(
		ctx context.Context, worksetID, operationType string, req workset.SaveDraftRequest,
	) (*workset.OperationView, error)
	GetOperation(ctx context.Context, worksetID, operationType string) (*workset.OperationView, error)
	StartGeneration(
		ctx context.Context, worksetID, operationType string, req workset.StartGenerationRequest,
	) (*workset.StartGenerationResult, error)
	GetGeneration(ctx context.Context, worksetID, operationType, generationID string) (*workset.GenerationView, error)
	PlanVerdicts(ctx context.Context, worksetID, operationType, planID string) (map[string]workset.MemberVerdict, error)
	StartExecution(
		ctx context.Context, worksetID, operationType, planID string, req workset.StartExecutionRequest,
	) (*workset.StartExecutionResult, error)
	GetExecution(
		ctx context.Context, worksetID, operationType, executionID string, read workset.ExecutionRead,
	) (*workset.ExecutionView, error)
	ExecutionVerdicts(
		ctx context.Context, worksetID, operationType, executionID string,
	) (map[string]workset.MemberVerdict, error)
}
