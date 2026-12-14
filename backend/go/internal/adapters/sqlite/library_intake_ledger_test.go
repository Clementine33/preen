package sqlite_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/library"
)

type ledgerFixture struct {
	t     *testing.T
	repo  *sqlite.Repository
	libID string
	scans int
}

const ledgerRoot = "/music"

func newLedgerFixture(t *testing.T) *ledgerFixture {
	t.Helper()
	repo := newTestRepository(t)
	lib, err := repo.CreateLibrary("music", ledgerRoot)
	if err != nil {
		t.Fatal(err)
	}
	return &ledgerFixture{t: t, repo: repo, libID: lib.ID}
}

// scan merges one full scan that leaves exactly these directories behind.
func (f *ledgerFixture) scan(names ...string) int {
	f.t.Helper()
	f.scans++
	session := fmt.Sprintf("scan-%d", f.scans)
	for _, name := range names {
		stageDir(f.t, f.repo, session, ledgerRoot, name)
	}
	outcome, err := f.repo.MergeStaging(session, f.libID, ledgerRoot)
	if err != nil {
		f.t.Fatalf("merge %v: %v", names, err)
	}
	return outcome.IntakeEnrolled
}

func (f *ledgerFixture) scanExpecting(count int, names ...string) {
	f.t.Helper()
	if got := f.scan(names...); got != count {
		f.t.Fatalf("enrolled %d copies, want %d for %v", got, count, names)
	}
}

// enable turns both switches on through the service, after a completed scan.
func (f *ledgerFixture) enable() {
	f.t.Helper()
	if err := f.repo.UpdateLibraryScanState(f.libID, library.ScanCompleted, "", time.Now()); err != nil {
		f.t.Fatal(err)
	}
	on := true
	if _, err := library.NewService(f.repo, nil, f.repo, nil).
		Patch(f.libID, library.PatchRequest{MetadataRefresh: &on, Rename: &on}); err != nil {
		f.t.Fatal(err)
	}
}

// pending lists the directories of the pending rows.
func (f *ledgerFixture) pending() []string {
	f.t.Helper()
	rows, err := f.repo.DB().Query(`
		SELECT wc.rel_path FROM intake_ledger l JOIN work_copies wc ON wc.id = l.copy_id
		WHERE l.state = 'pending' ORDER BY wc.rel_path`)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func (f *ledgerFixture) rowCount() int {
	f.t.Helper()
	var n int
	if err := f.repo.DB().QueryRow("SELECT COUNT(*) FROM intake_ledger").Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *ledgerFixture) wantPending(want ...string) {
	f.t.Helper()
	if got := f.pending(); !slices.Equal(got, want) {
		f.t.Fatalf("pending = %q, want %q", got, want)
	}
}

func TestScanEnrollsNewWorkAfterEnable(t *testing.T) {
	f := newLedgerFixture(t)
	f.scanExpecting(0, "RJ00000001 old")
	f.enable()
	f.scanExpecting(1, "RJ00000001 old", "RJ00000002 new")
	f.wantPending("RJ00000002 new")
	// The next scan finds nothing new: the existing row stays, none is added.
	f.scanExpecting(0, "RJ00000001 old", "RJ00000002 new")
	f.wantPending("RJ00000002 new")
}

func TestScanDoesNotEnrollRenamedMovedOrSecondCopies(t *testing.T) {
	f := newLedgerFixture(t)
	f.scanExpecting(0, "RJ00000001 old")
	f.enable()
	// Renamed in place: the old copy goes, a new one is created for the same work.
	f.scanExpecting(0, "RJ00000001 renamed")
	f.wantPending()
	// A second copy of a work already in the library.
	f.scanExpecting(0, "RJ00000001 renamed", "RJ00000001 second")
	f.wantPending()
}

func TestScanEnrollsEveryNewCopyOfAnAbsentWork(t *testing.T) {
	f := newLedgerFixture(t)
	f.scanExpecting(0, "RJ00000001 old")
	f.enable()
	f.scanExpecting(2, "RJ00000001 old", "RJ00000002 a", "RJ00000002 b")
	f.wantPending("RJ00000002 a", "RJ00000002 b")
}

func TestScanEnrollsNothingWhileSwitchesAreOff(t *testing.T) {
	f := newLedgerFixture(t)
	f.scanExpecting(0, "RJ00000001 old")
	f.scanExpecting(0, "RJ00000001 old", "RJ00000002 new")
	f.wantPending()

	// Enabled then disabled again: enrollment stops with the switches.
	f.enable()
	off := false
	if _, err := library.NewService(f.repo, nil, f.repo, nil).
		Patch(f.libID, library.PatchRequest{MetadataRefresh: &off, Rename: &off}); err != nil {
		t.Fatal(err)
	}
	f.scanExpecting(0, "RJ00000001 old", "RJ00000002 new", "RJ00000003 newer")
	f.wantPending()
}

func TestScanEnrollsNothingBeforeTheEnableTime(t *testing.T) {
	f := newLedgerFixture(t)
	f.scanExpecting(0, "RJ00000001 old")
	f.enable()
	future := time.Now().Add(time.Hour).UTC().Format("2006-01-02T15:04:05.000000000Z")
	if _, err := f.repo.DB().Exec("UPDATE libraries SET intake_enabled_at = ?", future); err != nil {
		t.Fatal(err)
	}
	f.scanExpecting(0, "RJ00000001 old", "RJ00000002 new")
	f.wantPending()
}

func TestLedgerRowFollowsItsCopy(t *testing.T) {
	f := newLedgerFixture(t)
	f.scan("RJ00000001 old")
	f.enable()
	f.scan("RJ00000001 old", "RJ00000002 new", "RJ00000003 other")
	f.wantPending("RJ00000002 new", "RJ00000003 other")

	// Preen's own rename keeps the copy id, so the row survives it.
	if err := f.repo.RelocateDirectoryAs(
		t.Context(), ledgerRoot, ledgerRoot+"/RJ00000002 new", ledgerRoot+"/RJ00000002 tidy", "",
	); err != nil {
		t.Fatal(err)
	}
	f.wantPending("RJ00000002 tidy", "RJ00000003 other")

	// A scan that no longer binds a directory deletes its row.
	f.scan("RJ00000001 old", "RJ00000002 tidy")
	f.wantPending("RJ00000002 tidy")

	if err := f.repo.DeleteLibrary(f.libID); err != nil {
		t.Fatal(err)
	}
	if n := f.rowCount(); n != 0 {
		t.Fatalf("ledger rows after library deletion = %d, want 0", n)
	}
}

func TestIntakeLedgerReadPagesAttentionAndIgnores(t *testing.T) {
	f := newLedgerFixture(t)
	f.scan("RJ00000001 a", "RJ00000002 b", "RJ00000003 c", "RJ00000004 d")
	f.enable()
	f.scan("RJ00000001 a", "RJ00000002 b", "RJ00000003 c", "RJ00000004 d", "RJ00000005 e", "RJ00000006 f")
	f.wantPending("RJ00000005 e", "RJ00000006 f")
	// Runs arrive in later tickets; stage attention rows by hand.
	if _, err := f.repo.DB().Exec(`
		INSERT INTO intake_ledger (copy_id, library_id, state, step, reason_code, updated_at)
		SELECT id, library_id, 'attention', CASE rel_path WHEN 'RJ00000001 a' THEN 'rename' END,
		       CASE rel_path WHEN 'RJ00000001 a' THEN 'TARGET_EXISTS' END, '2026-01-02T03:04:05.000000000Z'
		FROM work_copies WHERE rel_path IN ('RJ00000001 a', 'RJ00000002 b', 'RJ00000003 c')`); err != nil {
		t.Fatal(err)
	}

	view, err := f.repo.IntakeLedger(f.libID, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if view.Counts != (library.LedgerCounts{Pending: 2, Attention: 3}) || len(view.Entries) != 2 {
		t.Fatalf("page 1 = %+v", view)
	}
	first := view.Entries[0]
	if first.RelPath != "RJ00000001 a" || first.WorkCode != "RJ00000001" || first.Step != "rename" ||
		first.ReasonCode != "TARGET_EXISTS" || first.UpdatedAt.Year() != 2026 {
		t.Fatalf("first entry = %+v", first)
	}
	if view.Entries[1].RelPath != "RJ00000002 b" || view.Entries[1].Step != "" {
		t.Fatalf("second entry = %+v", view.Entries[1])
	}
	view, err = f.repo.IntakeLedger(f.libID, 2, 2)
	if err != nil || len(view.Entries) != 1 || view.Entries[0].RelPath != "RJ00000003 c" {
		t.Fatalf("page 2 = %+v, %v", view, err)
	}
	if view, err = f.repo.IntakeLedger(
		f.libID,
		2,
		4,
	); err != nil || len(view.Entries) != 0 ||
		view.Counts.Attention != 3 {
		t.Fatalf("past the end = %+v, %v", view, err)
	}

	// Ignoring one row is scoped to its library and idempotent.
	if err = f.repo.IgnoreIntakeCopy("another-library", first.CopyID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = f.repo.IgnoreIntakeCopy(f.libID, first.CopyID); err != nil {
			t.Fatal(err)
		}
	}
	if view, _ = f.repo.IntakeLedger(f.libID, 10, 0); view.Counts.Attention != 2 {
		t.Fatalf("after ignoring one: %+v", view.Counts)
	}
	n, err := f.repo.IgnoreIntakeState(f.libID, library.IntakeAttention)
	if err != nil || n != 2 {
		t.Fatalf("ignore attention = %d, %v", n, err)
	}
	f.wantPending("RJ00000005 e", "RJ00000006 f")
	n, err = f.repo.IgnoreIntakeState(f.libID, library.IntakePending)
	if err != nil || n != 2 || f.rowCount() != 0 {
		t.Fatalf("ignore pending = %d, %v, rows %d", n, err, f.rowCount())
	}
	if n, err = f.repo.IgnoreIntakeState(f.libID, library.IntakePending); err != nil || n != 0 {
		t.Fatalf("repeat ignore = %d, %v", n, err)
	}
}

func TestMergeCountsInsertedLedgerRowsOnly(t *testing.T) {
	f := newLedgerFixture(t)
	f.enable()
	f.scanExpecting(1, "RJ00000001")
	// Same ledger balance, different copy.
	f.scanExpecting(1, "RJ00000002")
	f.wantPending("RJ00000002")
	// A binding at the same path before the merge excludes a rebind.
	if _, err := f.repo.DB().Exec("UPDATE work_copies SET rel_path = 'RJ00000003'"); err != nil {
		t.Fatal(err)
	}
	f.scanExpecting(0, "RJ00000003")
	if _, err := f.repo.DB().Exec(`CREATE TRIGGER skip_insert BEFORE INSERT ON intake_ledger
        BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	f.scanExpecting(0, "RJ00000004")
	f.wantPending()
}

func TestFailedMergeDoesNotReportEnrollment(t *testing.T) {
	f := newLedgerFixture(t)
	f.enable()
	if _, err := f.repo.DB().Exec(`CREATE TRIGGER fail_second BEFORE INSERT ON intake_ledger
        WHEN EXISTS (SELECT 1 FROM intake_ledger) BEGIN SELECT RAISE(ABORT, 'failed'); END`); err != nil {
		t.Fatal(err)
	}
	stageDir(t, f.repo, "failed", ledgerRoot, "RJ00000001")
	stageDir(t, f.repo, "failed", ledgerRoot, "RJ00000002")
	outcome, err := f.repo.MergeStaging("failed", f.libID, ledgerRoot)
	if err == nil || outcome.IntakeEnrolled != 0 {
		t.Fatalf("failed merge = %+v, %v", outcome, err)
	}
	f.wantPending()
}
