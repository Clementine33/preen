package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/Clementine33/preen/backend/internal/dirrename"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/workset"
)

// intakeLedgerItemResponse is one attention copy of the Intake Ledger.
// step and reason_code are null until a run records where it stopped.
type intakeLedgerItemResponse struct {
	CopyID     string    `json:"copy_id"`
	WorkCode   string    `json:"work_code"`
	RelPath    string    `json:"rel_path"`
	Step       *string   `json:"step"`
	ReasonCode *string   `json:"reason_code"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// intakeRunResponse is the library's latest Automation Run. phase, step,
// done and total show the progress while result is running; passed, attention
// and deferred count how its copies were settled once it ended.
type intakeRunResponse struct {
	Result     string     `json:"result"      jsonschema:"enum=running,enum=succeeded,enum=refused,enum=stopped,enum=failed,enum=interrupted"`
	ReasonCode *string    `json:"reason_code"`
	WorksetID  *string    `json:"workset_id"`
	Step       *string    `json:"step"`
	Phase      *string    `json:"phase"       jsonschema:"enum=planning,enum=executing,enum=waiting_covers"`
	Done       int        `json:"done"`
	Total      int        `json:"total"`
	Passed     int        `json:"passed"`
	Attention  int        `json:"attention"`
	Deferred   int        `json:"deferred"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// intakeLedgerResponse is the GET /api/v1/libraries/{id}/intake payload: the
// counts of unfinished copies and one page of the attention rows
// (docs/api/intake.md).
type intakeLedgerResponse struct {
	Pending   int                        `json:"pending"`
	Attention int                        `json:"attention"`
	Items     []intakeLedgerItemResponse `json:"items"`
	// Run is the library's latest run; null before its first.
	Run *intakeRunResponse `json:"run"`
}

// intakeIgnoreResponse is the bulk ignore payload: how many rows were removed.
type intakeIgnoreResponse struct {
	Ignored int `json:"ignored"`
}

// intakeWorksetRequest is the POST /api/v1/libraries/{id}/intake/workset
// payload: the Workset the caller saw as current (absent when it saw none),
// which turns a concurrent replace into a conflict instead of an overwrite.
type intakeWorksetRequest struct {
	ExpectedCurrentID string `json:"expected_current_id"`
}

// intakeRoutes registers one library's Intake Ledger: counts, attention rows,
// ignoring and loading the attention copies into the Workset.
func (s *Server) intakeRoutes(mux *http.ServeMux, protect func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/libraries/{id}/intake", protect(http.HandlerFunc(s.getIntakeLedger)))
	mux.Handle("POST /api/v1/libraries/{id}/intake/workset", protect(http.HandlerFunc(s.postIntakeWorkset)))
	mux.Handle("DELETE /api/v1/libraries/{id}/intake/copies", protect(http.HandlerFunc(s.ignoreIntakeState)))
	mux.Handle("DELETE /api/v1/libraries/{id}/intake/copies/{copyId}", protect(http.HandlerFunc(s.ignoreIntakeCopy)))
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// writeIntakeError maps a library service error shared by the intake routes.
func writeIntakeError(w http.ResponseWriter, err error, message string) {
	if errors.Is(err, library.ErrLibraryNotFound) {
		writeError(w, http.StatusNotFound, "LIBRARY_NOT_FOUND", "library not found")
		return
	}
	writeInternal(w, err, message)
}

func (s *Server) getIntakeLedger(w http.ResponseWriter, r *http.Request) {
	page, refusal := parsePage(r)
	if refusal != nil {
		writeWorksError(w, refusal)
		return
	}
	limit, refusal := parseLimit(r)
	if refusal != nil {
		writeWorksError(w, refusal)
		return
	}
	view, err := s.deps.Library.IntakeLedger(r.PathValue("id"), limit, (page-1)*limit)
	if err != nil {
		writeIntakeError(w, err, "failed to read intake ledger")
		return
	}
	items := make([]intakeLedgerItemResponse, 0, len(view.Entries))
	for _, e := range view.Entries {
		items = append(items, intakeLedgerItemResponse{
			CopyID: e.CopyID, WorkCode: e.WorkCode, RelPath: e.RelPath,
			Step: nullIfEmpty(e.Step), ReasonCode: nullIfEmpty(e.ReasonCode), UpdatedAt: e.UpdatedAt,
		})
	}
	run, err := s.intakeRun(r.PathValue("id"))
	if err != nil {
		writeInternal(w, err, "failed to read intake run")
		return
	}
	writeJSON(w, http.StatusOK, intakeLedgerResponse{
		Pending: view.Counts.Pending, Attention: view.Counts.Attention, Items: items, Run: run,
	})
}

// postIntakeWorkset replaces the library's current Workset with every attention
// copy of the ledger, as a user replacement: the busy and replaced refusals and
// the idempotency key are the shared creation route's (docs/api/intake.md).
func (s *Server) postIntakeWorkset(w http.ResponseWriter, r *http.Request) {
	svc, err := s.worksetService()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "workset service not configured")
		return
	}
	var req intakeWorksetRequest
	if decodeErr := decodeJSON(w, r, &req); decodeErr != nil {
		writeDecodeError(w, decodeErr, "invalid intake workset payload")
		return
	}
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	// One row past the member limit is enough to refuse; the count says how many exist.
	view, err := s.deps.Library.IntakeLedger(lib.ID, workset.MaxMembers+1, 0)
	if err != nil {
		writeIntakeError(w, err, "failed to read intake ledger")
		return
	}
	switch {
	case view.Counts.Attention == 0:
		writeError(w, http.StatusConflict, "NO_ATTENTION_COPIES", "the intake ledger has no attention copies")
		return
	case view.Counts.Attention > workset.MaxMembers:
		writeError(w, http.StatusBadRequest, "TOO_MANY_CANDIDATES",
			"the attention copies exceed the workset member limit; ignore some or process them by hand")
		return
	}
	dirIDs := make([]string, 0, len(view.Entries))
	for _, e := range view.Entries {
		dirIDs = append(dirIDs, library.DirID(lib.ID, lib.RootPath, e.RelPath))
	}
	result, err := svc.CreateCurrentWorkset(r.Context(), workset.CreateCurrentRequest{
		LibraryID:         lib.ID,
		OperationType:     dirrename.Kind, // the batch is shared; the entry point only names a registered task
		Selection:         workset.Selection{DirIDs: dirIDs},
		ExpectedCurrentID: req.ExpectedCurrentID,
		IdempotencyKey:    r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		writeWorksetError(w, err)
		return
	}
	skipped := make([]skippedFolderResponse, 0, len(result.Skipped))
	for _, item := range result.Skipped {
		skipped = append(skipped, skippedFolderResponse{DirID: item.DirID, Reason: item.Reason})
	}
	status := http.StatusCreated
	if !result.Created {
		status = http.StatusOK
	}
	writeJSON(w, status, recordCreateResponse{
		Workset: toWorksetResponse(
			result.Workset,
		),
		Created:  result.Created,
		Recorded: result.Recorded,
		Skipped:  skipped,
	})
}

func (s *Server) ignoreIntakeCopy(w http.ResponseWriter, r *http.Request) {
	if err := s.deps.Library.IgnoreIntakeCopy(r.PathValue("id"), r.PathValue("copyId")); err != nil {
		writeIntakeError(w, err, "failed to ignore intake copy")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) ignoreIntakeState(w http.ResponseWriter, r *http.Request) {
	state := library.IgnoreState(r.URL.Query().Get("state"))
	if state != library.IntakePending && state != library.IntakeAttention {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "state must be pending or attention")
		return
	}
	n, err := s.deps.Library.IgnoreIntakeState(r.PathValue("id"), state)
	if err != nil {
		writeIntakeError(w, err, "failed to ignore intake copies")
		return
	}
	writeJSON(w, http.StatusOK, intakeIgnoreResponse{Ignored: n})
}

// intakeRun reads the library's latest run; nil when none is wired or recorded.
func (s *Server) intakeRun(libraryID string) (*intakeRunResponse, error) {
	if s.deps.Intake == nil {
		return nil, nil
	}
	run, err := s.deps.Intake.LastRun(libraryID)
	if err != nil || run == nil {
		return nil, err
	}
	return &intakeRunResponse{
		Result: string(run.Result), ReasonCode: nullIfEmpty(run.ReasonCode), WorksetID: nullIfEmpty(run.WorksetID),
		Step: nullIfEmpty(run.Step), Phase: nullIfEmpty(run.Phase), Done: run.Done, Total: run.Total,
		Passed: run.Passed, Attention: run.Attention, Deferred: run.Deferred,
		StartedAt: run.StartedAt, FinishedAt: run.FinishedAt,
	}, nil
}
