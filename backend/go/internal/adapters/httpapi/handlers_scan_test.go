package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/filesystem"
	"github.com/Clementine33/preen/backend/internal/adapters/httpapi"

	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/intake"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/testutil/inventoryfixture"
)

// seedScanTree writes a small real music tree on disk and returns its root.
func seedScanTree(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "music")
	for _, album := range []string{"RJ000001 album-01", "RJ000002 album-02"} {
		dir := filepath.Join(root, album)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "01.flac"), []byte("dummy"), 0o644); err != nil {
			t.Fatalf("write %s: %v", filepath.Join(dir, "01.flac"), err)
		}
	}
	return root
}

func TestScanSSEHappyPath(t *testing.T) {
	root := seedScanTree(t)

	var repo *sqlite.Repository
	engine := newTestServer(t, func(d *httpapi.Dependencies, fixture *sqlite.Repository) {
		repo = fixture
		wireInventory(d, fixture, nil)
	})

	// Create the library pointing at the temp tree.
	w := doRequest(t, engine, http.MethodPost, "/api/v1/libraries",
		map[string]string{"name": "Music", "root_path": root}, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201 (body=%s)", w.Code, w.Body.String())
	}
	var lib libraryBody
	if err := json.Unmarshal(w.Body.Bytes(), &lib); err != nil {
		t.Fatalf("decode library: %v", err)
	}

	// POST scan with an empty body: the library root path is scanned.
	w = doRequest(t, engine, http.MethodPost, "/api/v1/libraries/"+lib.ID+"/scans",
		map[string]any{}, map[string]string{"Accept": "text/event-stream"})
	if w.Code != http.StatusOK {
		t.Fatalf("scan status = %d, want 200 (body=%s)", w.Code, w.Body.String())
	}

	body := w.Body.String()
	t.Logf("scan body:\n%s", body)
	for _, want := range []string{"event: started", "event: progress", "event: completed"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
	if !strings.Contains(body, `"scan_id"`) {
		t.Errorf("completed event data missing scan_id (body=%s)", body)
	}
	if !strings.Contains(body, `"files_scanned"`) {
		t.Errorf("completed event data missing files_scanned (body=%s)", body)
	}

	// The overview listing reads the scanned inventory, so the scan is what
	// makes the library's folders visible.
	dirs, err := repo.ListLibraryDirs(lib.RootPath)
	if err != nil {
		t.Fatalf("ListLibraryDirs failed: %v", err)
	}
	if len(dirs) == 0 {
		t.Error("expected the scanned inventory to list the library's folders")
	}
}

// TestScanSSECancelledByRequestContext verifies that a canceled request
// context (client disconnect) yields a terminal `cancelled` SSE event and a
// `canceled` scan state, never `completed`.
func TestScanSSECancelledByRequestContext(t *testing.T) {
	root := seedScanTree(t)

	var repo *sqlite.Repository
	engine := newTestServer(t, func(d *httpapi.Dependencies, fixture *sqlite.Repository) {
		repo = fixture
		wireInventory(d, fixture, nil)
	})
	libID := createLibraryViaAPI(t, engine, "Music", root)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/libraries/"+libID+"/scans", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	ctx, cancel := context.WithCancel(req.Context())
	cancel()
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	body := w.Body.String()
	t.Logf("cancelled scan body:\n%s", body)
	for _, want := range []string{"event: started", "event: cancelled"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
	if strings.Contains(body, "event: completed") {
		t.Errorf("canceled scan must not emit completed (body=%s)", body)
	}

	lib, err := repo.GetLibrary(libID)
	if err != nil {
		t.Fatalf("GetLibrary failed: %v", err)
	}
	if lib.LastScanStatus != "canceled" {
		t.Errorf("last_scan_status = %q, want canceled", lib.LastScanStatus)
	}
}

// TestScanSSETypedFailureEmitsErrorEvent verifies that a typed scan failure
// (invalid root path) surfaces as an `error` SSE event with the usecase code
// and marks the library scan state failed.
func TestScanSSETypedFailureEmitsErrorEvent(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	var repo *sqlite.Repository
	engine := newTestServer(t, func(d *httpapi.Dependencies, fixture *sqlite.Repository) {
		repo = fixture
		wireInventory(d, fixture, nil)
	})
	libID := createLibraryViaAPI(t, engine, "Music", missing)

	w := doRequest(t, engine, http.MethodPost, "/api/v1/libraries/"+libID+"/scans",
		map[string]any{}, map[string]string{"Accept": "text/event-stream"})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", w.Code, w.Body.String())
	}

	body := w.Body.String()
	t.Logf("failed scan body:\n%s", body)
	if !strings.Contains(body, "event: error") {
		t.Errorf("body missing event: error (body=%s)", body)
	}
	if !strings.Contains(body, `"code":"ROOT_PATH_NOT_FOUND"`) {
		t.Errorf("error event data missing code ROOT_PATH_NOT_FOUND (body=%s)", body)
	}
	if strings.Contains(body, "event: completed") {
		t.Errorf("failed scan must not emit completed (body=%s)", body)
	}

	lib, err := repo.GetLibrary(libID)
	if err != nil {
		t.Fatalf("GetLibrary failed: %v", err)
	}
	if lib.LastScanStatus != "failed" {
		t.Errorf("last_scan_status = %q, want failed", lib.LastScanStatus)
	}
}

// admittedStore hides active scan sessions from admission, standing in for a
// second scan that passed admission before the first opened its session.
type admittedStore struct{ *sqlite.Repository }

func (admittedStore) HasActiveScanForRoot(string) (bool, error) { return false, nil }

// TestScanSSESameRootSessionConflictEmitsErrorEvent verifies that a scan
// losing the session race after the stream started answers an `error` event
// with SCAN_IN_PROGRESS and leaves the library's last scan state untouched.
func TestScanSSESameRootSessionConflictEmitsErrorEvent(t *testing.T) {
	root := seedScanTree(t)

	var repo *sqlite.Repository
	engine := newTestServer(t, func(d *httpapi.Dependencies, fixture *sqlite.Repository) {
		repo = fixture
		d.Inventory = inventory.NewService(
			inventory.NewPipeline(
				sqlite.NewScanStaging(fixture),
				filesystem.WalkRootEntriesParallel,
				filesystem.WalkFolderEntries,
				nil,
			),
			admittedStore{fixture},
			nil,
			fixture.UpdateLibraryScanState,
		)
	})
	libID := createLibraryViaAPI(t, engine, "Music", root)
	if err := repo.CreateScanSession(&inventory.ScanSession{
		SessionID: "other", RootPath: filepath.ToSlash(root), Kind: "full", Status: "running", StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}

	requests := []map[string]any{{}, {"root_path": root + "/"}, {"root_path": root + "/."}}
	if filepath.VolumeName(root) != "" {
		requests = append(requests, map[string]any{"root_path": strings.ToUpper(root)})
	}
	for _, request := range requests {
		w := doRequest(t, engine, http.MethodPost, "/api/v1/libraries/"+libID+"/scans",
			request, map[string]string{"Accept": "text/event-stream"})
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", w.Code, w.Body.String())
		}
		body := w.Body.String()
		if !strings.Contains(body, "event: error") || !strings.Contains(body, `"code":"SCAN_IN_PROGRESS"`) {
			t.Errorf("body missing error event with SCAN_IN_PROGRESS (body=%s)", body)
		}
	}

	lib, err := repo.GetLibrary(libID)
	if err != nil {
		t.Fatalf("GetLibrary failed: %v", err)
	}
	if lib.LastScanStatus != "" {
		t.Errorf("last_scan_status = %q, want unchanged", lib.LastScanStatus)
	}
}

// TestScanSSENilServiceGuard verifies that an unwired (nil) scanning entry
// produces a terminal error and a failed scan state instead of a mid-stream
// panic.
func TestScanSSENilServiceGuard(t *testing.T) {
	root := seedScanTree(t)

	var repo *sqlite.Repository
	engine := newTestServer(
		t,
		func(d *httpapi.Dependencies, fixture *sqlite.Repository) { repo = fixture },
	) // the scanning entry left nil
	libID := createLibraryViaAPI(t, engine, "Music", root)

	w := doRequest(t, engine, http.MethodPost, "/api/v1/libraries/"+libID+"/scans",
		map[string]any{}, map[string]string{"Accept": "text/event-stream"})
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (body=%s)", w.Code, w.Body.String())
	}
	code, _ := errorEnvelope(t, w)
	if code != "INTERNAL" {
		t.Fatalf("code = %q, want INTERNAL", code)
	}

	lib, err := repo.GetLibrary(libID)
	if err != nil {
		t.Fatalf("GetLibrary failed: %v", err)
	}
	if lib.LastScanStatus != "failed" {
		t.Errorf("last_scan_status = %q, want failed", lib.LastScanStatus)
	}
}

func TestScanSSERejectsRootOutsideLibrary(t *testing.T) {
	libraryRoot := seedScanTree(t)
	otherRoot := seedScanTree(t)

	var repo *sqlite.Repository
	engine := newTestServer(t, func(d *httpapi.Dependencies, fixture *sqlite.Repository) {
		repo = fixture
		wireInventory(d, fixture, nil)
	})
	libID := createLibraryViaAPI(t, engine, "Music", libraryRoot)

	w := doRequest(t, engine, http.MethodPost, "/api/v1/libraries/"+libID+"/scans",
		map[string]string{"root_path": otherRoot}, map[string]string{"Accept": "text/event-stream"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body=%s)", w.Code, w.Body.String())
	}
	code, _ := errorEnvelope(t, w)
	if code != "ROOT_PATH_OUTSIDE_LIBRARY" {
		t.Fatalf("code = %q, want ROOT_PATH_OUTSIDE_LIBRARY", code)
	}
	if strings.Contains(w.Body.String(), "event:") {
		t.Fatalf("rejected scan must not start SSE (body=%s)", w.Body.String())
	}
	dirs, err := repo.ListLibraryDirs(libraryRoot)
	if err != nil {
		t.Fatalf("ListLibraryDirs failed: %v", err)
	}
	if len(dirs) != 0 {
		t.Fatalf("rejected scan persisted %d directories", len(dirs))
	}
}

func TestScanRejectsInvalidModeBeforeAdmission(t *testing.T) {
	var repo *sqlite.Repository
	engine := newTestServer(t, func(_ *httpapi.Dependencies, fixture *sqlite.Repository) { repo = fixture })
	libID := createLibraryViaAPI(t, engine, "Music", seedScanTree(t))
	for _, mode := range []any{"unknown", "", "FULL", nil, 1, true, []string{"full"}, map[string]string{"mode": "full"}} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			w := doRequest(t, engine, http.MethodPost, "/api/v1/libraries/"+libID+"/scans",
				map[string]any{"mode": mode}, nil)
			code, _ := errorEnvelope(t, w)
			if w.Code != http.StatusBadRequest || code != "INVALID_SCAN_MODE" ||
				strings.Contains(w.Body.String(), "event:") {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
	lib, err := repo.GetLibrary(libID)
	if err != nil || lib.LastScanStatus != "" {
		t.Fatalf("rejected mode changed scan state: %+v, %v", lib, err)
	}
}

func TestScanSSEFullRescanFindsInPlaceRewrite(t *testing.T) {
	root := seedScanTree(t)
	leaf := filepath.Join(root, "RJ000001 album-01")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(leaf, old, old); err != nil {
		t.Fatal(err)
	}
	var repo *sqlite.Repository
	engine := newTestServer(t, func(d *httpapi.Dependencies, fixture *sqlite.Repository) {
		repo = fixture
		wireInventory(d, fixture, nil)
	})
	libID := createLibraryViaAPI(t, engine, "Music", root)
	scan := func(body map[string]string) {
		t.Helper()
		w := doRequest(t, engine, http.MethodPost, "/api/v1/libraries/"+libID+"/scans", body, nil)
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "text/event-stream" {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		for _, event := range []string{"started", "progress", "completed"} {
			if !strings.Contains(w.Body.String(), "event: "+event) {
				t.Fatalf("missing %s: %s", event, w.Body.String())
			}
		}
	}
	scan(map[string]string{})
	path := filepath.ToSlash(filepath.Join(leaf, "01.flac"))
	before, found, err := repo.EntryByPath(path)
	if err != nil || !found {
		t.Fatalf("initial file: %+v, %v", before, err)
	}
	if writeErr := os.WriteFile(path, []byte("rewritten audio"), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if timeErr := os.Chtimes(leaf, old, old); timeErr != nil {
		t.Fatal(timeErr)
	}
	scan(map[string]string{})
	afterDefault, _, err := repo.EntryByPath(path)
	if err != nil || afterDefault.Size != before.Size || afterDefault.ContentRev != before.ContentRev {
		t.Fatalf("default scan did not carry unchanged leaf: %+v, %v", afterDefault, err)
	}
	scan(map[string]string{"mode": "full"})
	afterFull, _, err := repo.EntryByPath(path)
	if err != nil || afterFull.Size != 15 || afterFull.ContentRev != before.ContentRev+1 {
		t.Fatalf("full rescan missed rewrite: %+v, %v", afterFull, err)
	}
}

func TestScanSSEUnknownLibrary(t *testing.T) {
	engine := newTestServer(t, nil)

	w := doRequest(t, engine, http.MethodPost, "/api/v1/libraries/does-not-exist/scans",
		map[string]any{}, map[string]string{"Accept": "text/event-stream"})
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (body=%s)", w.Code, w.Body.String())
	}
	code, _ := errorEnvelope(t, w)
	if code != "LIBRARY_NOT_FOUND" {
		t.Fatalf("code = %q, want LIBRARY_NOT_FOUND", code)
	}
}

// TestScanAcceptsEmptyBody verifies the body-less scan request contract: with
// no payload, the library root is scanned instead of failing with 400.
func TestScanAcceptsEmptyBody(t *testing.T) {
	root := seedScanTree(t)
	var repo *sqlite.Repository
	engine := newTestServer(t, func(d *httpapi.Dependencies, fixture *sqlite.Repository) {
		repo = fixture
		wireInventory(d, fixture, nil)
	})
	libID := createLibraryViaAPI(t, engine, "Music", root)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/libraries/"+libID+"/scans", nil)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{"event: started", "event: completed"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
	lib, err := repo.GetLibrary(libID)
	if err != nil {
		t.Fatalf("GetLibrary failed: %v", err)
	}
	if lib.LastScanStatus != "completed" {
		t.Errorf("last_scan_status = %q, want completed", lib.LastScanStatus)
	}
}

// TestScanRejectsUnknownBodyFields verifies malformed/non-optional scan bodies
// are rejected while the endpoint stays strict about payloads.
func TestScanRejectsInvalidPayloads(t *testing.T) {
	root := seedScanTree(t)
	engine := newTestServer(t, func(d *httpapi.Dependencies, fixture *sqlite.Repository) {
		wireInventory(d, fixture, nil)
	})
	libID := createLibraryViaAPI(t, engine, "Music", root)

	cases := []struct {
		name string
		body string
		want int
	}{
		{name: "unknown field", body: `{"rootpath":"/x"}`, want: http.StatusBadRequest},
		{name: "trailing content", body: `{} {}`, want: http.StatusBadRequest},
		{name: "malformed", body: `{`, want: http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/libraries/"+libID+"/scans", strings.NewReader(tc.body))
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d (body=%s)", w.Code, tc.want, w.Body.String())
			}
		})
	}
}

func TestLegacyLibraryOverlapScanAdmissionIsJSON(t *testing.T) {
	root := filepath.ToSlash(t.TempDir())
	member := root + "/RJ123456"
	if err := os.Mkdir(member, 0o755); err != nil {
		t.Fatal(err)
	}
	var repo *sqlite.Repository
	engine := newTestServer(t, func(d *httpapi.Dependencies, fixture *sqlite.Repository) {
		repo = fixture
		wireInventory(d, fixture, nil)
	})
	if _, err := repo.DB().Exec(`INSERT INTO libraries(id,name,root_path,root_path_key)
  VALUES('outer','outer',?,?),('inner','inner',?,?)`, root, root, member, member); err != nil {
		t.Fatal(err)
	}
	inventoryfixture.SeedInventory(t, repo,
		inventoryfixture.Row{Path: member, RootPath: root, IsDir: true, IsWorkRoot: true},
		inventoryfixture.Row{Path: member + "/track.mp3", RootPath: root})
	for _, path := range []string{
		"/api/v1/libraries/outer/scans", "/api/v1/libraries/inner/scans",
		"/api/v1/libraries/outer/tree/refresh?dir=" + library.DirID("outer", root, "RJ123456"),
	} {
		w := doRequest(t, engine, http.MethodPost, path, nil, nil)
		code, message := errorEnvelope(t, w)
		if w.Code != http.StatusConflict || code != "LIBRARY_ROOT_OVERLAP" || message == "" ||
			strings.Contains(w.Header().Get("Content-Type"), "text/event-stream") {
			t.Fatalf("%s: status=%d type=%s body=%s", path, w.Code, w.Header().Get("Content-Type"), w.Body.String())
		}
	}
	_, found, err := repo.EntryByPath(member + "/track.mp3")
	if err != nil || !found {
		t.Fatalf("refusal changed inventory: found=%v err=%v", found, err)
	}
}

// dispatchProbe is the intake entry the scan route dispatches to. Dispatch
// tries to admit a scan of its own: that only works once the finished scan
// released its slot.
type dispatchProbe struct {
	inventory inventory.Service
	root      string
	got       []string
	admitErr  error
}

func (p *dispatchProbe) Dispatch(libraryID string) {
	p.got = append(p.got, libraryID)
	release, err := p.inventory.AdmitLibraryScan(p.root)
	if err != nil {
		p.admitErr = err
		return
	}
	release()
}

func (*dispatchProbe) LastRun(string) (*intake.Run, error) { return nil, nil }

func TestScanDispatchesIntakeOnlyAfterSuccessAndSlotRelease(t *testing.T) {
	root := seedScanTree(t)
	probe := &dispatchProbe{root: root}
	engine := newTestServer(t, func(d *httpapi.Dependencies, fixture *sqlite.Repository) {
		wireInventory(d, fixture, admission.NewGate(fixture.HasActiveSession))
		probe.inventory = d.Inventory
		d.Intake = probe
	})
	libID := createLibraryViaAPI(t, engine, "Music", root)
	scan := func() *httptest.ResponseRecorder {
		return doRequest(t, engine, http.MethodPost, "/api/v1/libraries/"+libID+"/scans",
			map[string]any{}, map[string]string{"Accept": "text/event-stream"})
	}
	if w := scan(); !strings.Contains(w.Body.String(), "event: completed") {
		t.Fatalf("scan did not complete: %s", w.Body.String())
	}
	if len(probe.got) != 1 || probe.got[0] != libID || probe.admitErr != nil {
		t.Fatalf("dispatch after a successful scan: %v, admission %v", probe.got, probe.admitErr)
	}

	// A canceled scan dispatches nothing.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/libraries/"+libID+"/scans", strings.NewReader("{}"))
	ctx, cancel := context.WithCancel(req.Context())
	cancel()
	engine.ServeHTTP(httptest.NewRecorder(), req.WithContext(ctx))
	if len(probe.got) != 1 {
		t.Fatalf("a canceled scan dispatched: %v", probe.got)
	}

	// Neither does a failed one.
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	if w := scan(); !strings.Contains(w.Body.String(), "event: error") || len(probe.got) != 1 {
		t.Fatalf("a failed scan dispatched: %v (%s)", probe.got, w.Body.String())
	}
}
