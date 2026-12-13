package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/librarypath"
)

// scanRequest is the POST /api/v1/libraries/:id/scans payload. root_path is
// optional; when absent the library's own root path is scanned. mode is either
// omitted (Library Scan) or "full" (Full Rescan).
type scanRequest struct {
	RootPath *string         `json:"root_path"`
	Mode     json.RawMessage `json:"mode"`
}

// scanEventData is the JSON data of the started/progress/completed/cancelled/
// error SSE events. Fields are snake_case per the API conventions.
type scanEventData struct {
	Stage        string `json:"stage"`
	Message      string `json:"message,omitempty"`
	ScanID       string `json:"scan_id,omitempty"`
	RootPath     string `json:"root_path,omitempty"`
	FilesScanned int    `json:"files_scanned,omitempty"`
	DirsScanned  int    `json:"dirs_scanned,omitempty"`
	// The library's directories outside any work whose names carry more than
	// one work number. The list is capped and says so, so a large library
	// cannot turn the response into a transcript.
	DirsWithMultipleNumbers int      `json:"dirs_with_multiple_numbers,omitempty"`
	ExampleDirs             []string `json:"example_dirs,omitempty"`
	ExamplesTruncated       bool     `json:"examples_truncated,omitempty"`
	// Unaddressable Names the scan left out of the inventory; each is logged
	// (docs/api/libraries.md#scan-post--sse).
	UnaddressableNames int    `json:"unaddressable_names,omitempty"`
	Code               string `json:"code,omitempty"`
}

// writeScanAdmissionError maps a refused admission to its envelope: the gate's
// BUSY, or the scan's own code — an active execution refuses a full scan.
func writeScanAdmissionError(w http.ResponseWriter, err error) {
	if admission.IsBusy(err) {
		writeBusyError(w, err)
		return
	}
	if scanErr, ok := inventory.AsError(err); ok {
		writeError(w, http.StatusConflict, scanErr.Code, scanErr.Message)
		return
	}
	writeInternal(w, err, "failed to admit the scan")
}

// scanRootPath is the root a scan walks: the library's own, or the explicitly
// named one when it is that same root. Anything else is answered 400.
func scanRootPath(w http.ResponseWriter, libraryRoot string, requested *string) (string, bool) {
	if requested == nil {
		return libraryRoot, true
	}
	isLibraryRoot := librarypath.IsWithinRoot(libraryRoot, *requested) &&
		librarypath.IsWithinRoot(*requested, libraryRoot)
	if !isLibraryRoot {
		writeError(
			w,
			http.StatusBadRequest,
			"ROOT_PATH_OUTSIDE_LIBRARY",
			"root_path must match the selected library root",
		)
		return "", false
	}
	return *requested, true
}

// postLibraryScan streams a scan of the library root over SSE. The handler
// stays synchronous over the request lifecycle: the scan runs with
// r.Context(), so a client disconnect cancels the scan.
//
// Admission is taken here, before the stream is committed: a refusal is a 409
// envelope, never an event inside a response that already answered 200.
func (s *Server) postLibraryScan(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}

	var req scanRequest
	if decodeErr := decodeJSONAllowEmpty(w, r, &req); decodeErr != nil {
		writeDecodeError(w, decodeErr, "invalid scan payload")
		return
	}
	if req.Mode != nil {
		var mode string
		if err := json.Unmarshal(req.Mode, &mode); err != nil || mode != "full" {
			writeError(w, http.StatusBadRequest, "INVALID_SCAN_MODE", "mode must be omitted or full")
			return
		}
	}
	rootPath, ok := scanRootPath(w, lib.RootPath, req.RootPath)
	if !ok {
		return
	}

	// The scanning entry is optional in Dependencies (nil until wired); guard
	// before streaming so an unwired server reports a terminal error and a
	// failed scan state instead of panicking mid-stream.
	if s.deps.Inventory == nil {
		_ = s.deps.Library.RecordScanState(lib.ID, "failed", "scan service not configured", time.Now())
		writeError(w, http.StatusInternalServerError, "INTERNAL", "scan service not configured")
		return
	}

	// Registered before release so it runs after it: the intake run must not
	// start while this scan still holds the admission slot (ADR 0021).
	scanCompleted := false
	defer func() {
		if scanCompleted && s.deps.Intake != nil {
			s.deps.Intake.Dispatch(lib.ID)
		}
	}()
	release, err := s.deps.Inventory.AdmitLibraryScan(lib.RootPath)
	if err != nil {
		writeScanAdmissionError(w, err)
		return
	}
	defer release()

	sw, err := newSSEWriter(w)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "streaming not supported")
		return
	}

	// SSE response headers. WriteHeader commits the 200 with the stream headers
	// before the first event is written.
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	if sendErr := sw.Send("started", scanEventData{Stage: "scan", Message: "Scanning " + rootPath}); sendErr != nil {
		return
	}

	var finish func(error)
	var dirty []string
	if s.deps.AutoScan != nil {
		dirty, finish = s.deps.AutoScan.Manual(lib.ID)
	}
	result, err := s.deps.Inventory.Scan(
		r.Context(),
		inventory.Request{LibraryID: lib.ID, RootPath: rootPath, Full: req.Mode != nil, DirtyDirectories: dirty},
		func(ev inventory.Event) {
			// The entry emits started/progress/completed internally; only
			// progress is forwarded, the handler owns the terminal events.
			if ev.Type == "progress" {
				_ = sw.Send("progress", scanEventData{
					Stage:        "scan",
					FilesScanned: ev.FilesScanned,
					DirsScanned:  ev.DirsScanned,
				})
			}
		},
	)
	if finish != nil {
		finish(err)
	}
	if err != nil {
		sendScanError(sw, err)
		return
	}

	scanCompleted = true

	// The scanned inventory is the overview's whole input: there is no separate
	// derived folder table to rebuild, which is why a rescan cannot renumber
	// anything the workbench navigates by.
	_ = sw.Send("completed", scanEventData{
		Stage:                   "scan",
		ScanID:                  result.ScanID,
		RootPath:                result.RootPath,
		FilesScanned:            result.FilesScanned,
		DirsWithMultipleNumbers: result.DirsWithMultipleNumbers,
		ExampleDirs:             result.ExampleDirs,
		ExamplesTruncated:       result.ExamplesTruncated,
		UnaddressableNames:      result.Unaddressable,
	})
}

func sendScanError(sw *SSEWriter, err error) {
	if errors.Is(err, context.Canceled) {
		_ = sw.Send("cancelled", scanEventData{Stage: "scan", Message: "scan canceled"})
		return
	}
	code, message := "INTERNAL", err.Error()
	if scanErr, ok := inventory.AsError(err); ok {
		code, message = scanErr.Code, scanErr.Message
	}
	_ = sw.Send("error", scanEventData{Stage: "scan", Code: code, Message: message})
}
