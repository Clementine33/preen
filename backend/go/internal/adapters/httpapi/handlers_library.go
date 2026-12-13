package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/library"
)

// checkRoot is the save-time physical check of a root being set: a typo fails
// here as 400 LIBRARY_ROOT_INVALID instead of surfacing later as a failing
// scan. The library service stays lexical (docs/api/libraries.md), so the
// check sits at this boundary and a server without RootCheck skips it.
func (s *Server) checkRoot(w http.ResponseWriter, root string) bool {
	if s.deps.RootCheck == nil || s.deps.RootCheck(root) == nil {
		return true
	}
	writeError(w, http.StatusBadRequest, "LIBRARY_ROOT_INVALID", "library root must be an existing directory")
	return false
}

// library loads the library of the request path.
func (s *Server) library(w http.ResponseWriter, r *http.Request) (*library.Library, bool) {
	lib, err := s.deps.Library.Get(r.PathValue("id"))
	if err != nil {
		if errors.Is(err, library.ErrLibraryNotFound) {
			writeError(w, http.StatusNotFound, "LIBRARY_NOT_FOUND", "library not found")
			return nil, false
		}
		writeInternal(w, err, "failed to load library")
		return nil, false
	}
	return lib, true
}

// libraryListResponse is the GET /api/v1/libraries payload.
type libraryListResponse struct {
	Libraries []libraryResponse `json:"libraries"`
}

func (s *Server) listLibraries(w http.ResponseWriter, _ *http.Request) {
	libs, err := s.deps.Library.List()
	if err != nil {
		writeInternal(w, err, "failed to list libraries")
		return
	}
	out := make([]libraryResponse, 0, len(libs))
	for _, l := range libs {
		out = append(out, s.toLibraryResponse(l))
	}
	writeJSON(w, http.StatusOK, libraryListResponse{Libraries: out})
}

func (s *Server) createLibrary(w http.ResponseWriter, r *http.Request) {
	var req libraryCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, err, "invalid library payload")
		return
	}
	if !s.checkRoot(w, req.RootPath) {
		return
	}
	lib, err := s.deps.Library.Create(req.Name, req.RootPath)
	if err != nil {
		if errors.Is(err, library.ErrLibraryRootOverlap) {
			writeError(w, http.StatusConflict, "LIBRARY_ROOT_OVERLAP", err.Error())
			return
		}
		if errors.Is(err, library.ErrLibraryExists) {
			writeError(w, http.StatusConflict, "LIBRARY_EXISTS", "a library with this root path already exists")
			return
		}
		writeInternal(w, err, "failed to create library")
		return
	}
	writeJSON(w, http.StatusCreated, s.toLibraryResponse(lib))
}

func (s *Server) getLibrary(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.toLibraryResponse(lib))
}

// patchLibrary edits one library's name, storage class, remote mark,
// automatic-scan switch and intake switches in one transaction (library.Patch),
// so a refusal changes nothing. Only the fields the
// request carries change; the root is fixed at creation, so a root_path field
// is an unknown field.
func (s *Server) patchLibrary(w http.ResponseWriter, r *http.Request) {
	var req libraryPatchRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, err, "invalid library payload")
		return
	}

	var storageClass *library.StorageClass
	if req.StorageClass != nil {
		var raw string
		if err := json.Unmarshal(req.StorageClass, &raw); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_STORAGE_CLASS", library.ErrInvalidStorageClass.Error())
			return
		}
		value := library.StorageClass(raw)
		if value != library.StorageHDD && value != library.StorageSSD {
			writeError(w, http.StatusBadRequest, "INVALID_STORAGE_CLASS", library.ErrInvalidStorageClass.Error())
			return
		}
		storageClass = &value
	}
	remote, ok := optionalBool(w, "remote", req.Remote)
	if !ok {
		return
	}
	autoScan, ok := optionalBool(w, "auto_scan", req.AutoScan)
	if !ok {
		return
	}
	updated, err := s.deps.Library.Patch(r.PathValue("id"), library.PatchRequest{
		Name: req.Name, StorageClass: storageClass, Remote: remote, AutoScan: autoScan,
		MetadataRefresh: req.IntakeMetadataRefresh, Rename: req.IntakeRename,
	})
	if err != nil {
		switch {
		case errors.Is(err, library.ErrIntakeRequiresSuccessfulScan):
			writeError(w, http.StatusConflict, "INTAKE_REQUIRES_SUCCESSFUL_SCAN", err.Error())
		case errors.Is(err, library.ErrInvalidStorageClass):
			writeError(w, http.StatusBadRequest, "INVALID_STORAGE_CLASS", err.Error())
		case errors.Is(err, library.ErrLibraryNotFound):
			writeError(w, http.StatusNotFound, "LIBRARY_NOT_FOUND", "library not found")
		default:
			writeInternal(w, err, "failed to update library")
		}
		return
	}
	writeJSON(w, http.StatusOK, s.toLibraryResponse(updated))
}

// optionalBool decodes an omittable JSON boolean field; null, being neither
// omitted nor a boolean, is refused like any other non-boolean value.
func optionalBool(w http.ResponseWriter, field string, raw json.RawMessage) (*bool, bool) {
	if raw == nil {
		return nil, true
	}
	var value bool
	if string(raw) == "null" || json.Unmarshal(raw, &value) != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", field+" must be a boolean")
		return nil, false
	}
	return &value, true
}

// deleteLibrary removes a library entry together with its record; the media and
// the recovery directory on disk stay. The admission slot is the library
// service's to take, so a busy process answers BUSY before this id is even
// looked up (ADR 0002; ADR 0001).
func (s *Server) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	err := s.deps.Library.Delete(r.PathValue("id"))
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case admission.IsBusy(err):
		writeBusyError(w, err)
	case errors.Is(err, library.ErrLibraryNotFound):
		writeError(w, http.StatusNotFound, "LIBRARY_NOT_FOUND", "library not found")
	case errors.Is(err, library.ErrGenerationInProgress):
		writeError(
			w,
			http.StatusConflict,
			"GENERATION_IN_PROGRESS",
			"cancel active generations before deleting the library",
		)
	case errors.Is(err, library.ErrExecutionInProgress):
		writeError(
			w,
			http.StatusConflict,
			"EXECUTION_IN_PROGRESS",
			"cancel active executions before deleting the library",
		)
	default:
		writeInternal(w, err, "failed to delete library")
	}
}
