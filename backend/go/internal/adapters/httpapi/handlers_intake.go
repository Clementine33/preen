package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/Clementine33/preen/backend/internal/library"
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

// intakeLedgerResponse is the GET /api/v1/libraries/{id}/intake payload: the
// counts of unfinished copies and one page of the attention rows
// (docs/api/intake.md).
type intakeLedgerResponse struct {
	Pending   int                        `json:"pending"`
	Attention int                        `json:"attention"`
	Items     []intakeLedgerItemResponse `json:"items"`
}

// intakeIgnoreResponse is the bulk ignore payload: how many rows were removed.
type intakeIgnoreResponse struct {
	Ignored int `json:"ignored"`
}

// intakeRoutes registers one library's Intake Ledger: counts, attention rows and ignoring.
func (s *Server) intakeRoutes(mux *http.ServeMux, protect func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/libraries/{id}/intake", protect(http.HandlerFunc(s.getIntakeLedger)))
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
	writeJSON(w, http.StatusOK, intakeLedgerResponse{
		Pending: view.Counts.Pending, Attention: view.Counts.Attention, Items: items,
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
