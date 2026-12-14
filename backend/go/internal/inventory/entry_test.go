package inventory_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/filesystem"
	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/works"
)

// fakeScanStore reports full-scan execution admission; member refresh remains
// allowed for these non-rename execution fixtures.
type fakeScanStore struct {
	executing bool
	planning  map[string]bool // roots with queued/running planning
	scanning  map[string]bool // roots with an active scan session
	err       error
	asked     []string
}

func (*fakeScanStore) CheckScanRoot(string) error { return nil }

func (f *fakeScanStore) HasActiveExecutionForRoot(rootPath string) (bool, error) {
	f.asked = append(f.asked, rootPath)
	return f.executing, f.err
}

func (f *fakeScanStore) HasActiveGenerationForRoot(rootPath string) (bool, error) {
	return f.planning[rootPath], nil
}

func (f *fakeScanStore) HasActiveScanForRoot(rootPath string) (bool, error) {
	return f.scanning[rootPath], nil
}

func (f *fakeScanStore) HasActiveRenameExecutionForRoot(rootPath string) (bool, error) {
	return false, nil
}

// newEntry wires the scanning entry over a real pipeline and a real store, the
// way the process does, and returns what the entry recorded on the library row
// plus the repository, so a test can read the state a scan leaves behind.
func newEntry(t *testing.T, store inventory.Store) (inventory.Service, *[]string, *sqlite.Repository) {
	t.Helper()
	repo, err := sqlite.NewRepository(filepath.Join(t.TempDir(), "entry.db"))
	if err != nil {
		t.Fatalf("open repository: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	var recorded []string
	svc := inventory.NewService(
		inventory.NewPipeline(
			sqlite.NewScanStaging(repo),
			filesystem.WalkRootEntriesParallel,
			filesystem.WalkFolderEntries,
			nil,
		),
		store,
		nil,
		func(_, status, message string, _ time.Time) error {
			recorded = append(recorded, status+":"+message)
			return nil
		},
	)
	return svc, &recorded, repo
}

// TestScanValidatesTheRoot pins the validation contract: a missing root, a
// non-directory root and an empty root are told apart by code, and each answers
// exactly one terminal error event before returning.
func TestScanValidatesTheRoot(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "somefile.txt")
	if err := os.WriteFile(filePath, []byte("x"), 0644); err != nil {
		t.Fatalf("write fixture file: %v", err)
	}
	svc, recorded, _ := newEntry(t, &fakeScanStore{})

	cases := []struct {
		name     string
		root     string
		selected []string
		code     string
	}{
		{name: "empty selected range", root: dir, selected: []string{}, code: "SELECTED_ROOTS_EMPTY"},
		{name: "absolute selected root", root: dir, selected: []string{dir}, code: "PATH_INVALID"},
		{name: "empty", root: "", code: "ROOT_PATH_REQUIRED"},
		{name: "missing", root: filepath.Join(dir, "does-not-exist"), code: "ROOT_PATH_NOT_FOUND"},
		{name: "file-as-root", root: filePath, code: "ROOT_PATH_NOT_DIRECTORY"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var events []inventory.Event
			_, err := svc.Scan(
				context.Background(),
				inventory.Request{LibraryID: "lib-1", RootPath: tc.root, SelectedRoots: tc.selected},
				func(ev inventory.Event) {
					events = append(events, ev)
				},
			)
			scanErr, ok := inventory.AsError(err)
			if !ok {
				t.Fatalf("expected *inventory.Error, got %T: %v", err, err)
			}
			if scanErr.Code != tc.code {
				t.Errorf("code = %q, want %q", scanErr.Code, tc.code)
			}
			if len(events) != 1 || events[0].Type != "error" {
				t.Errorf("expected a single error event, got %+v", events)
			}
		})
	}
	if len(*recorded) != len(cases) {
		t.Fatalf("library records = %v, want one per refused scan", *recorded)
	}
	for _, rec := range *recorded {
		if rec[:len("failed")] != "failed" {
			t.Errorf("a refused scan recorded %q, want a failed outcome", rec)
		}
	}
}

// TestScanEmitsEventsAndRecordsTheOutcome covers the happy path: started ->
// progress -> completed in that order, a result that matches the events, and a
// completed outcome on the library row.
func TestScanEmitsEventsAndRecordsTheOutcome(t *testing.T) {
	const n = 10
	dir := t.TempDir()
	for i := range n {
		if err := os.WriteFile(filepath.Join(dir, "song"+string(rune('a'+i))+".wav"), []byte("x"), 0644); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
	}
	svc, recorded, _ := newEntry(t, &fakeScanStore{})

	var events []inventory.Event
	result, err := svc.Scan(
		context.Background(),
		inventory.Request{LibraryID: "lib-1", RootPath: dir},
		func(ev inventory.Event) {
			events = append(events, ev)
		},
	)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}
	if len(events) < 2 || events[0].Type != "started" || events[len(events)-1].Type != "completed" {
		t.Fatalf("events = %+v, want started ... completed", events)
	}
	if result.ScanID == "" || events[len(events)-1].ScanID != result.ScanID {
		t.Fatalf(
			"the completed event must carry the result's scan id (%+v vs %q)",
			events[len(events)-1],
			result.ScanID,
		)
	}
	if result.FilesScanned != n {
		t.Errorf("files scanned = %d, want %d", result.FilesScanned, n)
	}
	if len(*recorded) != 1 || (*recorded)[0] != "completed:" {
		t.Fatalf("library records = %v, want one completed outcome", *recorded)
	}
}

// TestScanRefusedBySameRootSessionIsNotAFailedScan pins that a scan losing
// the session race to another scan of its root never ran: it answers
// SCAN_IN_PROGRESS with an error event, records nothing on the library row and
// leaves no session of its own.
func TestScanRefusedBySameRootSessionIsNotAFailedScan(t *testing.T) {
	dir := t.TempDir()
	svc, recorded, repo := newEntry(t, &fakeScanStore{})
	root := filepath.ToSlash(dir)
	if err := repo.CreateScanSession(&inventory.ScanSession{
		SessionID: "other", RootPath: root, Kind: "full", Status: "running", StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}

	var events []inventory.Event
	_, err := svc.Scan(
		context.Background(),
		inventory.Request{LibraryID: "lib-1", RootPath: dir},
		func(ev inventory.Event) { events = append(events, ev) },
	)
	if scanErr, ok := inventory.AsError(err); !ok || scanErr.Code != "SCAN_IN_PROGRESS" {
		t.Fatalf("err = %v, want SCAN_IN_PROGRESS", err)
	}
	if len(events) == 0 || events[len(events)-1].Type != "error" {
		t.Errorf("events = %+v, want a terminal error event", events)
	}
	if len(*recorded) != 0 {
		t.Errorf("library records = %v, want none", *recorded)
	}
	sessions, err := repo.ListScanSessionsByRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].SessionID != "other" || sessions[0].Status != "running" {
		t.Errorf("sessions = %+v, want only the other scan's running row", sessions)
	}
}

// TestAdmissionChecksAreNotSharedAcrossScanKinds pins the difference the two
// scan entries have: a full scan refuses while an execution is running (it
// rewrites the inventory that execution validates against), while a member
// refresh never asks — it reads one subtree, and the page refresh route must
// keep working during an execution.
func TestAdmissionChecksAreNotSharedAcrossScanKinds(t *testing.T) {
	store := &fakeScanStore{executing: true}
	svc, _, _ := newEntry(t, store)

	_, err := svc.AdmitLibraryScan("/music")
	scanErr, ok := inventory.AsError(err)
	if !ok || scanErr.Code != "EXECUTION_IN_PROGRESS" {
		t.Fatalf("full scan admission = %v, want EXECUTION_IN_PROGRESS while an execution runs", err)
	}

	release, err := svc.AdmitMemberRefresh("/library")
	if err != nil {
		t.Fatalf("a member refresh must be admitted during an execution: %v", err)
	}
	release()
	if len(store.asked) != 1 {
		t.Fatalf("store asked %v, want the execution check for the full scan only", store.asked)
	}
}

// TestAdmissionRefusalPropagatesTheGateError pins two things at once: two scans
// may run together (the gate counts them and only excludes file management and
// maintenance), and while direct file management holds the slot the refusal
// crosses the seam as the gate's own type — the HTTP layer maps it to 409 BUSY,
// which only works while it is not wrapped in a scan error.
func TestAdmissionRefusalPropagatesTheGateError(t *testing.T) {
	repo, err := sqlite.NewRepository(filepath.Join(t.TempDir(), "gate.db"))
	if err != nil {
		t.Fatalf("open repository: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	gate := admission.NewGate(nil)
	svc := inventory.NewService(
		inventory.NewPipeline(
			sqlite.NewScanStaging(repo),
			filesystem.WalkRootEntriesParallel,
			filesystem.WalkFolderEntries,
			nil,
		),
		&fakeScanStore{},
		gate,
		nil,
	)

	// Two scans run beside each other: the gate counts them and excludes only
	// file management and maintenance.
	first, err := svc.AdmitMemberRefresh("/library")
	if err != nil {
		t.Fatalf("first refresh admission: %v", err)
	}
	second, err := svc.AdmitMemberRefresh("/library")
	if err != nil {
		t.Fatalf("a second scan runs beside the first: %v", err)
	}

	// While file management holds the exclusive slot every scan is refused, and
	// the refusal keeps the gate's type: the HTTP layer maps it to 409 BUSY,
	// which only works while it is not wrapped in a scan error.
	if _, busyErr := gate.BeginManual(); busyErr == nil {
		t.Fatal("file management must wait for the running scans")
	}
	first()
	second()

	manual, err := gate.BeginManual()
	if err != nil {
		t.Fatalf("take the file-management slot once the scans released it: %v", err)
	}
	defer manual()

	if _, err = svc.AdmitMemberRefresh("/library"); !admission.IsBusy(err) {
		t.Fatalf("a refresh while file management runs must be refused as busy, got %v", err)
	}
	if _, err = svc.AdmitLibraryScan("/music"); !admission.IsBusy(err) {
		t.Fatalf("a library scan while file management runs must be refused as busy, got %v", err)
	}
}

// TestRefreshMemberValidatesItsPaths keeps the refresh's own validation
// contract: it reports what is wrong with the member path instead of scanning
// whatever it was handed.
func TestRefreshMemberValidatesItsPaths(t *testing.T) {
	svc, _, _ := newEntry(t, &fakeScanStore{})
	dir := t.TempDir()
	filePath := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(filePath, []byte("x"), 0644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	cases := []struct {
		name   string
		folder string
		root   string
		code   string
	}{
		{name: "missing-args", folder: "", root: "", code: "MEMBER_PATH_REQUIRED"},
		{name: "missing", folder: filepath.Join(dir, "nope"), root: dir, code: "MEMBER_PATH_NOT_FOUND"},
		{name: "file", folder: filePath, root: dir, code: "MEMBER_PATH_NOT_DIRECTORY"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.RefreshMember(context.Background(), tc.folder, tc.root)
			scanErr, ok := inventory.AsError(err)
			if !ok {
				t.Fatalf("expected *inventory.Error, got %T: %v", err, err)
			}
			if scanErr.Code != tc.code {
				t.Errorf("code = %q, want %q", scanErr.Code, tc.code)
			}
			if errors.Is(err, context.Canceled) {
				t.Error("a refused refresh is not a cancellation")
			}
		})
	}
}

// TestScanForwardsTheLibraryToTheBindingMerge pins the link the HTTP scan path
// depends on: entry.Scan must pass the request's library id into the pipeline,
// or the merge skips the binding reconciliation and a scan leaves no works
// behind (ADR 0009).
func TestScanForwardsTheLibraryToTheBindingMerge(t *testing.T) {
	dir := t.TempDir()
	workDir := filepath.Join(dir, "RJ01113012")
	if err := os.Mkdir(workDir, 0o755); err != nil {
		t.Fatalf("make work directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "track01.wav"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write fixture audio: %v", err)
	}

	svc, _, repo := newEntry(t, &fakeScanStore{})
	lib, err := repo.CreateLibrary("binding library", dir)
	if err != nil {
		t.Fatalf("create library: %v", err)
	}

	if _, scanErr := svc.Scan(
		context.Background(),
		inventory.Request{LibraryID: lib.ID, RootPath: dir},
		nil,
	); scanErr != nil {
		t.Fatalf("Scan failed: %v", scanErr)
	}

	page, err := repo.ListWorks(works.Filter{Limit: 10})
	if err != nil {
		t.Fatalf("list works: %v", err)
	}
	if len(page.Works) != 1 {
		t.Fatalf("works = %d, want the one RJ-named direct child to be bound", len(page.Works))
	}
	if page.Works[0].ID != works.WorkCode("RJ01113012") {
		t.Errorf("rj = %q, want RJ01113012", page.Works[0].ID)
	}
	if page.Works[0].CopyCount != 1 {
		t.Errorf("copy_count = %d, want 1", page.Works[0].CopyCount)
	}
}

// TestLibraryScanAdmissionRefusesOnlySameLibraryPlanningAndScans pins the two
// same-root refusals and that another library's tasks never block.
func TestLibraryScanAdmissionRefusesOnlySameLibraryPlanningAndScans(t *testing.T) {
	store := &fakeScanStore{
		planning: map[string]bool{"/music": true},
		scanning: map[string]bool{"/books": true},
	}
	svc, _, _ := newEntry(t, store)

	for root, code := range map[string]string{"/music": "GENERATION_IN_PROGRESS", "/books": "SCAN_IN_PROGRESS"} {
		_, err := svc.AdmitLibraryScan(root)
		scanErr, ok := inventory.AsError(err)
		if !ok || scanErr.Kind != inventory.ErrKindConflict || scanErr.Code != code {
			t.Errorf("admission of %s = %v, want conflict %s", root, err, code)
		}
	}
	release, err := svc.AdmitLibraryScan("/games")
	if err != nil {
		t.Fatalf("another library's planning or scan must not block: %v", err)
	}
	release()
}

// TestAutomaticScanKeepsItsMergeToItsRoot: an automatic scan's merge names its
// root, so the media-facts backfill stays in that library; a manual scan's
// spans every root.
func TestAutomaticScanKeepsItsMergeToItsRoot(t *testing.T) {
	repo, err := sqlite.NewRepository(filepath.Join(t.TempDir(), "auto.db"))
	if err != nil {
		t.Fatalf("open repository: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	var merged []string
	svc := inventory.NewService(
		inventory.NewPipeline(
			sqlite.NewScanStaging(repo),
			filesystem.WalkRootEntriesParallel,
			filesystem.WalkFolderEntries,
			func(root string) { merged = append(merged, root) },
		),
		&fakeScanStore{},
		nil,
		nil,
	)
	root := filepath.ToSlash(t.TempDir())
	for _, automatic := range []bool{false, true} {
		req := inventory.Request{LibraryID: "lib-1", RootPath: root, Automatic: automatic}
		if _, err := svc.Scan(t.Context(), req, func(inventory.Event) {}); err != nil {
			t.Fatalf("scan (automatic %v): %v", automatic, err)
		}
	}
	if len(merged) != 2 || merged[0] != "" || merged[1] != root {
		t.Errorf("merge scopes = %q, want manual \"\" then automatic %q", merged, root)
	}
}

func TestCanceledScanSkipsRootStat(t *testing.T) {
	svc, recorded, _ := newEntry(t, &fakeScanStore{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req := inventory.Request{LibraryID: "a", RootPath: filepath.Join(t.TempDir(), "missing"), Automatic: true}
	_, err := svc.Scan(ctx, req, nil)
	if !errors.Is(err, context.Canceled) || len(*recorded) != 1 || (*recorded)[0] != "canceled:" {
		t.Fatalf("expected cancellation before missing root validation: %v %v", err, *recorded)
	}
}

type failCompletion struct {
	*fakeStagingStore
}

func (f failCompletion) UpdateScanSessionStatus(id, status, code, message string) error {
	if status == "completed" {
		return errors.New("completion failed")
	}
	return f.fakeStagingStore.UpdateScanSessionStatus(id, status, code, message)
}

func TestScanReportsEnrollmentOnlyAfterCompletion(t *testing.T) {
	root := t.TempDir()
	store := &fakeStagingStore{MergeOutcome: inventory.MergeOutcome{IntakeEnrolled: 2}}
	entry := func(staging inventory.StagingStore) inventory.Service {
		pipeline := inventory.NewPipeline(
			staging, filesystem.WalkRootEntriesParallel, filesystem.WalkFolderEntries, nil,
		)
		return inventory.NewService(pipeline, &fakeScanStore{}, nil, nil)
	}
	req := inventory.Request{LibraryID: "lib", RootPath: root}
	for _, full := range []bool{false, true} {
		req.Full = full
		res, err := entry(store).Scan(t.Context(), req, nil)
		if err != nil || res.IntakeEnrolled != 2 {
			t.Fatalf("full=%v: %+v, %v", full, res, err)
		}
	}
	res, err := entry(failCompletion{store}).Scan(t.Context(), req, nil)
	if err == nil || res.IntakeEnrolled != 0 || store.MergeCalls != 3 {
		t.Fatalf("failed completion: %+v, %v, merges=%d", res, err, store.MergeCalls)
	}
}

func TestSelectedScanDoesNotEnroll(t *testing.T) {
	svc, _, _ := newEntry(t, &fakeScanStore{})
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "RJ00000001"), 0755); err != nil {
		t.Fatal(err)
	}
	result, err := svc.Scan(t.Context(), inventory.Request{
		LibraryID: "lib", RootPath: root, Automatic: true, SelectedRoots: []string{"RJ00000001"},
	}, nil)
	if err != nil || result.IntakeEnrolled != 0 {
		t.Fatalf("selected scan: %+v, %v", result, err)
	}
}
