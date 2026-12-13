package sqlite_test

import (
	"sync"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/inventory"
)

func TestRepository_ScanSessionMethods(t *testing.T) {
	repo := newTestRepository(t)

	session := &inventory.ScanSession{
		SessionID: "scan-001",
		RootPath:  "/music",
		ScopePath: nil,
		Kind:      "full",
		Status:    "running",
		StartedAt: time.Now(),
	}

	if err := repo.CreateScanSession(session); err != nil {
		t.Fatalf("CreateScanSession failed: %v", err)
	}

	fetched, err := repo.GetScanSession("scan-001")
	if err != nil {
		t.Fatalf("GetScanSession failed: %v", err)
	}
	if fetched.Status != "running" {
		t.Errorf("expected status running, got %s", fetched.Status)
	}

	if updateErr := repo.UpdateScanSessionStatus("scan-001", "completed", "", ""); updateErr != nil {
		t.Fatalf("UpdateScanSessionStatus failed: %v", updateErr)
	}

	fetched, err = repo.GetScanSession("scan-001")
	if err != nil {
		t.Fatalf("GetScanSession failed: %v", err)
	}
	if fetched.Status != "completed" {
		t.Errorf("expected status completed, got %s", fetched.Status)
	}
}

func TestRepository_CreateAndGetScanSession_ScopePathNullableRoundTrip(t *testing.T) {
	repo := newTestRepository(t)

	session1 := &inventory.ScanSession{
		SessionID: "scan-full",
		RootPath:  "/music",
		ScopePath: nil,
		Kind:      "full",
		Status:    "running",
		StartedAt: time.Now(),
	}

	if err := repo.CreateScanSession(session1); err != nil {
		t.Fatalf("CreateScanSession failed: %v", err)
	}

	fetched1, err := repo.GetScanSession("scan-full")
	if err != nil {
		t.Fatalf("GetScanSession failed: %v", err)
	}
	if fetched1.ScopePath != nil {
		t.Errorf("expected scope_path nil for full scan, got %s", *fetched1.ScopePath)
	}
	// One root holds one active session at a time.
	if updateErr := repo.UpdateScanSessionStatus("scan-full", "completed", "", ""); updateErr != nil {
		t.Fatalf("UpdateScanSessionStatus failed: %v", updateErr)
	}

	scopePathVal := "/music/albums"
	session2 := &inventory.ScanSession{
		SessionID: "scan-folder",
		RootPath:  "/music",
		ScopePath: &scopePathVal,
		Kind:      "folder",
		Status:    "running",
		StartedAt: time.Now(),
	}

	if createErr := repo.CreateScanSession(session2); createErr != nil {
		t.Fatalf("CreateScanSession failed: %v", createErr)
	}

	fetched2, err := repo.GetScanSession("scan-folder")
	if err != nil {
		t.Fatalf("GetScanSession failed: %v", err)
	}
	if fetched2.ScopePath == nil {
		t.Errorf("expected scope_path '/music/albums', got nil")
	} else if *fetched2.ScopePath != "/music/albums" {
		t.Errorf("expected scope_path '/music/albums', got %s", *fetched2.ScopePath)
	}
}

//nolint:funlen // long lifecycle scenario
func TestRepository_RunRetentionCleanupBatch_ScanEligibility(t *testing.T) {
	repo := newTestRepository(t)

	cutoff := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	oldTime := cutoff.Add(-24 * time.Hour) // before cutoff
	newTime := cutoff.Add(24 * time.Hour)  // after cutoff

	// 1) Completed scan with old finished_at → should be deleted
	completedOld := &inventory.ScanSession{
		SessionID: "scan-completed-old",
		RootPath:  "/music",
		Kind:      "full",
		Status:    "completed",
		StartedAt: oldTime.Add(-1 * time.Hour),
	}
	if err := repo.CreateScanSession(completedOld); err != nil {
		t.Fatalf("create completed-old scan: %v", err)
	}
	// Set finished_at to old time via status update, then patch to exact oldTime
	if err := repo.UpdateScanSessionStatus("scan-completed-old", "completed", "", ""); err != nil {
		t.Fatalf("update status: %v", err)
	}
	_, err := repo.DB().Exec(
		"UPDATE scan_sessions SET finished_at = ? WHERE session_id = ?",
		oldTime.Format(time.RFC3339Nano),
		"scan-completed-old",
	)
	if err != nil {
		t.Fatalf("patch finished_at: %v", err)
	}

	// 2) Newer scan → should be retained
	newerScan := &inventory.ScanSession{
		SessionID: "scan-new",
		RootPath:  "/music",
		Kind:      "full",
		Status:    "completed",
		StartedAt: newTime,
	}
	if createErr := repo.CreateScanSession(newerScan); createErr != nil {
		t.Fatalf("create new scan: %v", createErr)
	}
	if updateErr := repo.UpdateScanSessionStatus("scan-new", "completed", "", ""); updateErr != nil {
		t.Fatalf("update new scan status: %v", updateErr)
	}

	// 3) Old started_at but new finished_at → COALESCE(finished_at, started_at) picks finished_at → retained
	coalesceScan := &inventory.ScanSession{
		SessionID: "scan-coalesce-precedence",
		RootPath:  "/music",
		Kind:      "full",
		Status:    "completed",
		StartedAt: oldTime, // started_at < cutoff
	}
	if createErr := repo.CreateScanSession(coalesceScan); createErr != nil {
		t.Fatalf("create coalesce-precedence scan: %v", createErr)
	}
	if updateErr := repo.UpdateScanSessionStatus("scan-coalesce-precedence", "completed", "", ""); updateErr != nil {
		t.Fatalf("update coalesce-precedence scan status: %v", updateErr)
	}
	_, err = repo.DB().Exec(
		"UPDATE scan_sessions SET finished_at = ? WHERE session_id = ?",
		newTime.Format(time.RFC3339Nano),
		"scan-coalesce-precedence",
	)
	if err != nil {
		t.Fatalf("patch coalesce-precedence finished_at: %v", err)
	}

	// 4) Running scan with old started_at → must be RETAINED: retention deletes
	// terminal rows only, so age alone never purges a row a scan may still own.
	// A row left behind by a dead process is finalized by
	// InterruptStaleScanSessions at startup, not deleted here. Created last
	// because it keeps the root's one active session.
	runningOld := &inventory.ScanSession{
		SessionID: "scan-running-old",
		RootPath:  "/music",
		Kind:      "full",
		Status:    "running",
		StartedAt: oldTime,
	}
	if createErr := repo.CreateScanSession(runningOld); createErr != nil {
		t.Fatalf("create running-old scan: %v", createErr)
	}

	// Run one retention batch
	stats, err := repo.RunRetentionCleanupBatch(t.Context(), cutoff, cutoff, 0)
	if err != nil {
		t.Fatalf("RunRetentionCleanupBatch: %v", err)
	}

	if stats.DeletedScanSessions != 1 {
		t.Errorf("DeletedScanSessions = %d, want 1 (only the terminal row past the cutoff)", stats.DeletedScanSessions)
	}

	// Verify the retained scans remain: the newer one, the coalesce-precedence
	// one, and the old running one that is not terminal.
	var count int
	if countErr := repo.DB().QueryRow("SELECT COUNT(*) FROM scan_sessions").Scan(&count); countErr != nil {
		t.Fatalf("count scan_sessions: %v", countErr)
	}
	if count != 3 {
		t.Fatalf("scan_sessions remaining = %d, want 3", count)
	}

	rows, err := repo.DB().Query("SELECT session_id FROM scan_sessions ORDER BY session_id")
	if err != nil {
		t.Fatalf("query retained scans: %v", err)
	}
	defer rows.Close()

	var retained []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan retained id: %v", err)
		}
		retained = append(retained, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows iteration: %v", err)
	}

	wantRetained := map[string]bool{"scan-new": true, "scan-coalesce-precedence": true, "scan-running-old": true}
	for _, id := range retained {
		if !wantRetained[id] {
			t.Errorf("unexpected retained scan %q", id)
		}
		delete(wantRetained, id)
	}
	for id := range wantRetained {
		t.Errorf("missing expected retained scan %q", id)
	}

	// Explicitly verify COALESCE precedence: old started_at + new finished_at → retained
	var coalesceExists bool
	if err := repo.DB().
		QueryRow("SELECT EXISTS(SELECT 1 FROM scan_sessions WHERE session_id = 'scan-coalesce-precedence')").
		Scan(&coalesceExists); err != nil {
		t.Fatalf("check coalesce-precedence row: %v", err)
	}
	if !coalesceExists {
		t.Error(
			"scan-coalesce-precedence row was deleted; COALESCE(finished_at, started_at) should have chosen finished_at (new) over started_at (old)",
		)
	}
}

func TestRepository_InterruptStaleScanSessions(t *testing.T) {
	repo := newTestRepository(t)

	// A scan only ever writes these three states while it is running, so at
	// startup they all belong to a process that died without finalizing them.
	for _, status := range []string{"queued", "running", "merging"} {
		session := &inventory.ScanSession{
			SessionID: "scan-" + status,
			RootPath:  "/music-" + status, // one active session per root
			Kind:      "full",
			Status:    status,
			StartedAt: time.Now(),
		}
		if err := repo.CreateScanSession(session); err != nil {
			t.Fatalf("create %s scan: %v", status, err)
		}
	}

	done := &inventory.ScanSession{
		SessionID: "scan-done",
		RootPath:  "/music",
		Kind:      "full",
		Status:    "running",
		StartedAt: time.Now(),
	}
	if err := repo.CreateScanSession(done); err != nil {
		t.Fatalf("create completed scan: %v", err)
	}
	if err := repo.UpdateScanSessionStatus("scan-done", "completed", "", ""); err != nil {
		t.Fatalf("complete scan: %v", err)
	}

	// No TEMP database survives the process that owned these sessions.

	interrupted, err := repo.InterruptStaleScanSessions()
	if err != nil {
		t.Fatalf("InterruptStaleScanSessions: %v", err)
	}
	if interrupted != 3 {
		t.Errorf("interrupted = %d, want 3", interrupted)
	}
	var staged int
	if countErr := repo.DB().
		QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name='entries_staging'").
		Scan(&staged); countErr != nil {
		t.Fatal(countErr)
	}
	if staged != 0 {
		t.Errorf("staging rows = %d, want every dead session's staging dropped", staged)
	}

	for _, status := range []string{"queued", "running", "merging"} {
		session, fetchErr := repo.GetScanSession("scan-" + status)
		if fetchErr != nil {
			t.Fatalf("get %s scan: %v", status, fetchErr)
		}
		if session.Status != "interrupted" {
			t.Errorf("%s scan status = %q, want interrupted", status, session.Status)
		}
		if session.ErrorCode != "INTERRUPTED" {
			t.Errorf("%s scan error_code = %q, want INTERRUPTED", status, session.ErrorCode)
		}
		// finished_at is what retention judges the row by; without it the row
		// would still be aged by started_at.
		if session.FinishedAt.IsZero() {
			t.Errorf("%s scan finished_at not set", status)
		}
	}

	completed, err := repo.GetScanSession("scan-done")
	if err != nil {
		t.Fatalf("get completed scan: %v", err)
	}
	if completed.Status != "completed" {
		t.Errorf("terminal scan status = %q, want completed (unchanged)", completed.Status)
	}

	// Idempotent: a later startup finds nothing left to finalize.
	again, err := repo.InterruptStaleScanSessions()
	if err != nil {
		t.Fatalf("second InterruptStaleScanSessions: %v", err)
	}
	if again != 0 {
		t.Errorf("second pass interrupted = %d, want 0", again)
	}
}

func requireScanInProgress(t *testing.T, err error) {
	t.Helper()
	scanErr, ok := inventory.AsError(err)
	if !ok || scanErr.Kind != inventory.ErrKindConflict || scanErr.Code != "SCAN_IN_PROGRESS" {
		t.Fatalf("err = %v, want conflict SCAN_IN_PROGRESS", err)
	}
}

// TestScanSessionCreationIsExclusivePerRoot pins that two scans of one root
// that both passed admission cannot both open a session: the first to commit
// runs, the other is refused with SCAN_IN_PROGRESS and leaves no row.
func TestScanSessionCreationIsExclusivePerRoot(t *testing.T) {
	repo := newTestRepository(t)

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			<-start
			errs[i] = repo.CreateScanSession(&inventory.ScanSession{
				SessionID: []string{"scan-a", "scan-b"}[i], RootPath: "/music",
				Kind: "full", Status: "running", StartedAt: time.Now(),
			})
		})
	}
	close(start)
	wg.Wait()

	var failed error
	switch {
	case errs[0] == nil && errs[1] != nil:
		failed = errs[1]
	case errs[1] == nil && errs[0] != nil:
		failed = errs[0]
	default:
		t.Fatalf("errs = %v, want exactly one session created", errs)
	}
	requireScanInProgress(t, failed)
	sessions, err := repo.ListScanSessionsByRoot("/music")
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 {
		t.Fatalf("sessions = %d, want only the winner's row", len(sessions))
	}
}

func TestScanSessionActiveStatesBlockTheRootUntilTerminal(t *testing.T) {
	for _, status := range []string{"queued", "running", "merging"} {
		t.Run(status, func(t *testing.T) {
			repo := newTestRepository(t)
			create := func(id, kind string) error {
				return repo.CreateScanSession(&inventory.ScanSession{
					SessionID: id, RootPath: "/music", Kind: kind, Status: "running", StartedAt: time.Now(),
				})
			}
			if err := create("first", "full"); err != nil {
				t.Fatal(err)
			}
			if err := repo.UpdateScanSessionStatus("first", status, "", ""); err != nil {
				t.Fatal(err)
			}
			requireScanInProgress(t, create("second", "selected"))

			if err := repo.UpdateScanSessionStatus("first", "completed", "", ""); err != nil {
				t.Fatal(err)
			}
			if err := create("second", "selected"); err != nil {
				t.Fatalf("after the first session ended: %v", err)
			}
		})
	}
}

func TestScanSessionsOfDifferentRootsRunTogether(t *testing.T) {
	repo := newTestRepository(t)

	start := make(chan struct{})
	roots := []string{"/music", "/voice"}
	errs := make([]error, len(roots))
	var wg sync.WaitGroup
	for i, root := range roots {
		wg.Go(func() {
			<-start
			errs[i] = repo.CreateScanSession(&inventory.ScanSession{
				SessionID: "scan-" + root[1:], RootPath: root, Kind: "full", Status: "running", StartedAt: time.Now(),
			})
		})
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("root %s: %v", roots[i], err)
		}
	}
}

// TestMemberRefreshSessionsOnlyExcludeOtherScanKinds pins that two member
// refreshes ('folder') of one root run together, while a folder session and a
// full or selected session of that root exclude each other.
func TestMemberRefreshSessionsOnlyExcludeOtherScanKinds(t *testing.T) {
	t.Run("folder with folder", func(t *testing.T) {
		repo := newTestRepository(t)
		start := make(chan struct{})
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() {
				<-start
				errs[i] = repo.CreateScanSession(&inventory.ScanSession{
					SessionID: []string{"folder-a", "folder-b"}[i], RootPath: "/music",
					Kind: "folder", Status: "running", StartedAt: time.Now(),
				})
			})
		}
		close(start)
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Errorf("concurrent member refresh: %v", err)
			}
		}
	})

	for _, tc := range []struct{ active, next string }{
		{"full", "folder"}, {"folder", "full"}, {"folder", "selected"},
	} {
		t.Run(tc.next+" after active "+tc.active, func(t *testing.T) {
			repo := newTestRepository(t)
			for i, kind := range []string{tc.active, tc.next} {
				err := repo.CreateScanSession(&inventory.ScanSession{
					SessionID: []string{"first", "second"}[i], RootPath: "/music",
					Kind: kind, Status: "running", StartedAt: time.Now(),
				})
				if i == 0 && err != nil {
					t.Fatal(err)
				}
				if i == 1 {
					requireScanInProgress(t, err)
				}
			}
		})
	}
}
