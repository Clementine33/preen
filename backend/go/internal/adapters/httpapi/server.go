package httpapi

import (
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/Clementine33/preen/backend/internal/cleanup"
	"github.com/Clementine33/preen/backend/internal/collections"
	"github.com/Clementine33/preen/backend/internal/conversion"
	"github.com/Clementine33/preen/backend/internal/fileops"
	"github.com/Clementine33/preen/backend/internal/intake"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/notify"
	"github.com/Clementine33/preen/backend/internal/thumbnail"
	"github.com/Clementine33/preen/backend/internal/updatecheck"
	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/coverdelivery"
	"github.com/Clementine33/preen/backend/internal/workset"
)

// Dependencies carries the wiring for the HTTP API. Inventory is used by the
// scan and refresh routes; WorksetService by the workset routes; Catalog by the
// settings routes that hold the classifier tag library. Any
// may be nil until wired, and the handlers guard against that.
type Dependencies struct {
	// Library is the media-library business entry: creation, edits and
	// deletions go through it, so a deletion takes the admission slot without
	// the HTTP layer knowing about it.
	Library *library.Service
	// RootCheck optionally verifies at creation that a library root exists as
	// a directory; nil skips it.
	RootCheck   func(root string) error
	Catalog     *conversion.Catalog
	Token       string
	CORSOrigins []string
	Version     string
	// StartedAt and DiagnosticLog head and fill Log Export; DiagnosticLog
	// returns the in-memory tail of the process's own log output.
	StartedAt     time.Time
	DiagnosticLog func() []byte
	// WebRoot optionally serves the built application, confined to this directory.
	WebRoot    *os.Root
	Inventory  inventory.Service
	MediaFacts *inventory.MediaEnricher
	// WorksChanged signals committed catalog changes on the same root stream
	// as MediaFacts; LocalCovers adds each listed work's on-disk cover.
	WorksChanged   *notify.Hub
	LocalCovers    works.LocalCovers
	WorksetService workset.Service
	// FileOps applies direct file management inside a member. It and every
	// other path that takes an admission slot own that decision themselves, so
	// the HTTP layer never holds the gate.
	FileOps *fileops.Service
	// Works is the catalog entry: the ordinary listing, one work's detail, the
	// source metadata imports and the single user's data about a work.
	Works       *works.Service
	Collections *collections.Service
	// Thumbs renders and caches manifest image thumbnails (ADR 0013); a
	// read-only path that takes no admission slot.
	Thumbs  *thumbnail.Service
	Covers  *coverdelivery.Service
	Cleanup *cleanup.Service
	// UpdateCheck is the process's one release check; nil reads as none.
	UpdateCheck *updatecheck.Service
	// Intake dispatches the Automation Run after a successful scan and reports
	// each library's latest run; nil means no intake is wired.
	Intake IntakeRuns
}

// IntakeRuns is the intake service as the scan and intake routes use it.
type IntakeRuns interface {
	// Dispatch starts a run for the library in the background.
	Dispatch(libraryID string)
	// LastRun returns the library's latest run, nil when it has none.
	LastRun(libraryID string) (*intake.Run, error)
}

// Dependencies names no storage: every route reaches its business entry, and
// each of those declares the port it reads and writes through.

type Server struct{ deps Dependencies }

func NewServer(deps Dependencies) http.Handler {
	s := &Server{deps: deps}
	mux := http.NewServeMux()
	s.publicRoutes(mux)
	protect := authMiddleware(deps.Token)
	s.cleanupRoutes(mux, protect)
	mux.Handle("GET /api/v1/inventory/media-facts/events", protect(http.HandlerFunc(s.mediaFactsEvents)))
	mux.Handle("POST /api/v1/libraries", protect(http.HandlerFunc(s.createLibrary)))
	mux.Handle("GET /api/v1/libraries", protect(http.HandlerFunc(s.listLibraries)))
	mux.Handle("GET /api/v1/libraries/{id}", protect(http.HandlerFunc(s.getLibrary)))
	mux.Handle("PATCH /api/v1/libraries/{id}", protect(http.HandlerFunc(s.patchLibrary)))
	mux.Handle("DELETE /api/v1/libraries/{id}", protect(http.HandlerFunc(s.deleteLibrary)))
	mux.Handle("POST /api/v1/libraries/{id}/scans", protect(http.HandlerFunc(s.postLibraryScan)))
	// The workbench overview lists every scanned work root; a member tree
	// is read by its library-relative path and refreshed by re-scanning that
	// member.
	mux.Handle("GET /api/v1/libraries/{id}/dirs", protect(http.HandlerFunc(s.listLibraryDirs)))
	mux.Handle("GET /api/v1/libraries/{id}/tree", protect(http.HandlerFunc(s.getMemberTree)))
	mux.Handle("POST /api/v1/libraries/{id}/tree/refresh", protect(http.HandlerFunc(s.refreshMemberTree)))
	s.intakeRoutes(mux, protect)
	// Direct file management: the second, explicitly non-plan write path.
	mux.Handle("POST /api/v1/libraries/{id}/file-operations", protect(http.HandlerFunc(s.applyFileOperation)))
	// The current processing record of one (library, operation): at most one
	// exists, and creating it replaces the one the caller saw.
	mux.Handle(
		"GET /api/v1/libraries/{id}/operations/{type}/current",
		protect(http.HandlerFunc(s.getCurrentRecord)),
	)
	mux.Handle(
		"PUT /api/v1/libraries/{id}/operations/{type}/current",
		protect(http.HandlerFunc(s.putCurrentRecord)),
	)
	// The work catalog: the ordinary listing and one work's detail, the source
	// metadata import, the single user's data and tags, and the protected
	// permanent deletion. Copies are maintained by scanning, so there is no
	// binding route here.
	s.collectionRoutes(mux, protect)
	mux.Handle("GET /api/v1/works", protect(http.HandlerFunc(s.listWorks)))
	mux.Handle("GET /api/v1/works/{rj}/copies/{copyId}/cover", protect(http.HandlerFunc(s.getCopyCover)))
	mux.Handle("GET /api/v1/works/{rj}", protect(http.HandlerFunc(s.getWork)))
	// The file manifest of one work: every bound copy's tree as the detail
	// page's deck, bay and leaf read it (ADR 0013).
	mux.Handle("GET /api/v1/works/{rj}/content", protect(http.HandlerFunc(s.getWorkContent)))
	// One manifest file's bytes: the copy, the member-relative path, and the
	// HTTP semantics (range, revalidation, content typing) in ADR 0013.
	// Elements load it by address, so it also takes the token as a query
	// parameter.
	mux.Handle(
		"GET /api/v1/works/{rj}/content/{copy}/{path...}",
		mediaAuthMiddleware(deps.Token)(http.HandlerFunc(s.getWorkContentFile)),
	)
	// One manifest image's thumbnail at a served height (ADR 0013); a list's
	// <img> loads it by address too.
	mux.Handle(
		"GET /api/v1/works/{rj}/thumbs/{copy}/{path...}",
		mediaAuthMiddleware(deps.Token)(http.HandlerFunc(s.getWorkThumb)),
	)
	mux.Handle("PUT /api/v1/works/{rj}/metadata", protect(http.HandlerFunc(s.putWorkMetadata)))
	mux.Handle("PATCH /api/v1/works/{rj}/user-data", protect(http.HandlerFunc(s.patchWorkUserData)))
	s.listeningRoutes(mux, protect)
	mux.Handle("PUT /api/v1/works/{rj}/user-tags", protect(http.HandlerFunc(s.putWorkUserTags)))
	mux.Handle("DELETE /api/v1/works/{rj}", protect(http.HandlerFunc(s.deleteWork)))
	mux.Handle("GET /api/v1/works/random", protect(http.HandlerFunc(s.randomWork)))
	// The filterable source entities, each feeding the listing parameter of
	// the same name.
	s.facetRoutes(mux, protect)
	mux.Handle("GET /api/v1/user-tags", protect(http.HandlerFunc(s.listUserTags)))
	mux.Handle("POST /api/v1/user-tags", protect(http.HandlerFunc(s.createUserTag)))
	mux.Handle("PATCH /api/v1/user-tags/{id}", protect(http.HandlerFunc(s.patchUserTag)))
	mux.Handle("DELETE /api/v1/user-tags/{id}", protect(http.HandlerFunc(s.deleteUserTag)))
	s.settingsRoutes(mux, protect)
	mux.Handle("GET /api/v1/update-check", protect(http.HandlerFunc(s.getUpdateCheck)))
	mux.Handle("GET /api/v1/classifier-tags", protect(http.HandlerFunc(s.listClassifierTags)))
	mux.Handle("POST /api/v1/classifier-tags", protect(http.HandlerFunc(s.addClassifierTag)))
	mux.Handle("DELETE /api/v1/classifier-tags/{id}", protect(http.HandlerFunc(s.deleteClassifierTag)))
	mux.Handle("GET /api/v1/worksets", protect(http.HandlerFunc(s.listWorksets)))
	mux.Handle("GET /api/v1/worksets/{id}", protect(http.HandlerFunc(s.getWorkset)))
	mux.Handle("PATCH /api/v1/worksets/{id}", protect(http.HandlerFunc(s.patchWorkset)))
	s.taskSettingsRoutes(mux, protect)
	// Workset operations: every mutable planning resource is addressed through
	// its (workset, operation type) ownership. There is no workset-level draft,
	// planning session or revision route, and no revision-history route: a
	// record keeps exactly one plan, the current one.
	mux.Handle("GET /api/v1/worksets/{id}/operations/{type}", protect(http.HandlerFunc(s.getOperation)))
	mux.Handle("GET /api/v1/worksets/{id}/operations/{type}/draft", protect(http.HandlerFunc(s.getOperationDraft)))
	mux.Handle("PUT /api/v1/worksets/{id}/operations/{type}/draft", protect(http.HandlerFunc(s.putOperationDraft)))
	mux.Handle("POST /api/v1/worksets/{id}/operations/{type}/revisions", protect(http.HandlerFunc(s.startGeneration)))
	s.revisionRoutes(mux, protect)
	// Execution sessions: the only write path to the disk. The session is
	// addressed through its operation, never by a workset-level route.
	mux.Handle(
		"POST /api/v1/worksets/{id}/operations/{type}/revisions/{planId}/executions",
		protect(http.HandlerFunc(s.startExecution)),
	)
	mux.Handle(
		"GET /api/v1/worksets/{id}/operations/{type}/executions/{executionId}",
		protect(http.HandlerFunc(s.getExecution)),
	)
	mux.Handle(
		"GET /api/v1/worksets/{id}/operations/{type}/executions/{executionId}/events",
		protect(http.HandlerFunc(s.executionEvents)),
	)
	mux.Handle(
		"POST /api/v1/worksets/{id}/operations/{type}/executions/{executionId}/cancel",
		protect(http.HandlerFunc(s.cancelExecution)),
	)
	mux.Handle(
		"GET /api/v1/worksets/{id}/operations/{type}/planning-sessions/{genId}",
		protect(http.HandlerFunc(s.getGeneration)),
	)
	mux.Handle(
		"GET /api/v1/worksets/{id}/operations/{type}/planning-sessions/{genId}/events",
		protect(http.HandlerFunc(s.generationEvents)),
	)
	mux.Handle(
		"POST /api/v1/worksets/{id}/operations/{type}/planning-sessions/{genId}/cancel",
		protect(http.HandlerFunc(s.cancelGeneration)),
	)
	s.executionCoverRoutes(mux, protect)
	return recoveryMiddleware(
		corsMiddleware(deps.CORSOrigins)(webMiddleware(deps.WebRoot, routingCompatibilityMiddleware(mux))),
	)
}

// executionCoverRoutes registers the cover delivery of one execution.
func (s *Server) executionCoverRoutes(mux *http.ServeMux, protect func(http.Handler) http.Handler) {
	base := "/api/v1/worksets/{id}/operations/{type}/executions/{executionId}/covers"
	mux.Handle("GET "+base, protect(http.HandlerFunc(s.getExecutionCovers)))
	mux.Handle("POST "+base+"/retry", protect(http.HandlerFunc(s.retryExecutionCovers)))
	mux.Handle("POST "+base+"/cancel", protect(http.HandlerFunc(s.cancelExecutionCovers)))
}

func routingCompatibilityMiddleware(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		escapedPath := r.URL.EscapedPath()
		if path.Clean(r.URL.Path) != r.URL.Path || strings.Contains(strings.ToLower(escapedPath), "%2f") {
			writeRoutingError(w, r, http.StatusNotFound)
			return
		}
		_, pattern := mux.Handler(r)
		if pattern == "" || r.Method == http.MethodHead {
			methods := allowedMethods(mux, r)
			if len(methods) == 0 {
				writeRoutingError(w, r, http.StatusNotFound)
				return
			}
			w.Header().Set("Allow", strings.Join(methods, ", "))
			writeRoutingError(w, r, http.StatusMethodNotAllowed)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func writeRoutingError(w http.ResponseWriter, r *http.Request, status int) {
	if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
		if status == http.StatusNotFound {
			writeError(w, status, "NOT_FOUND", "route not found")
		} else {
			writeError(w, status, "METHOD_NOT_ALLOWED", "method not allowed")
		}
		return
	}
	if status == http.StatusNotFound {
		http.NotFound(w, r)
		return
	}
	http.Error(w, http.StatusText(status), status)
}

func allowedMethods(mux *http.ServeMux, r *http.Request) []string {
	methods := make([]string, 0, 4)
	for _, method := range []string{http.MethodDelete, http.MethodGet, http.MethodPatch, http.MethodPost, http.MethodPut} {
		probe := r.Clone(r.Context())
		probe.Method = method
		_, pattern := mux.Handler(probe)
		if pattern != "" {
			methods = append(methods, method)
		}
	}
	sort.Strings(methods)
	return methods
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	version := s.deps.Version
	if version == "" {
		version = "dev"
	}
	writeJSON(w, http.StatusOK, healthResponse{OK: true, Version: version, WorksetMaxMembers: workset.MaxMembers})
}
