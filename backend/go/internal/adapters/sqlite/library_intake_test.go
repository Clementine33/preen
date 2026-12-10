package sqlite_test

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/works"
)

type intakeFixture struct {
	t    *testing.T
	repo *sqlite.Repository
	svc  *library.Service
	id   string
}

func newIntakeFixture(t *testing.T) *intakeFixture {
	t.Helper()
	repo, err := sqlite.NewRepository(filepath.Join(t.TempDir(), "intake.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	lib, err := repo.CreateLibrary("Music", "/music")
	if err != nil {
		t.Fatal(err)
	}
	return &intakeFixture{t: t, repo: repo, svc: library.NewService(repo, nil, repo, nil), id: lib.ID}
}

func (f *intakeFixture) intake() library.Intake {
	f.t.Helper()
	l, err := f.repo.GetLibrary(f.id)
	if err != nil {
		f.t.Fatal(err)
	}
	return l.Intake
}

func (f *intakeFixture) scanned(status string) {
	f.t.Helper()
	if err := f.repo.UpdateLibraryScanState(f.id, status, "", time.Now()); err != nil {
		f.t.Fatal(err)
	}
}

func TestLibraryIntakeDefaultsOffAndRefusesWithoutSuccessfulScan(t *testing.T) {
	f := newIntakeFixture(t)
	on := true
	if in := f.intake(); in.MetadataRefresh || in.Rename || in.EnabledAt != nil {
		t.Fatalf("defaults = %+v, want all off", in)
	}
	// Never scanned, then failed, then canceled: every enable is refused and nothing changes.
	for _, status := range []string{"", "failed", "canceled"} {
		if status != "" {
			f.scanned(status)
		}
		if _, err := f.svc.Patch(
			f.id,
			library.PatchRequest{MetadataRefresh: &on},
		); !errors.Is(
			err,
			library.ErrIntakeRequiresSuccessfulScan,
		) {
			t.Fatalf("status %q: err = %v, want refusal", status, err)
		}
		if in := f.intake(); in.MetadataRefresh || in.EnabledAt != nil {
			t.Fatalf("status %q: refused enable changed state: %+v", status, in)
		}
	}
	if _, err := f.svc.Patch(
		"missing",
		library.PatchRequest{MetadataRefresh: &on},
	); !errors.Is(
		err,
		library.ErrLibraryNotFound,
	) {
		t.Fatalf("unknown library err = %v", err)
	}
}

func TestLibraryIntakeEnabledAtIsFixedWidthAndKeptByTheSecondSwitch(t *testing.T) {
	f := newIntakeFixture(t)
	on := true
	f.scanned(library.ScanCompleted)
	before := time.Now().Add(-time.Second)
	if _, err := f.svc.Patch(f.id, library.PatchRequest{MetadataRefresh: &on}); err != nil {
		t.Fatal(err)
	}
	first := f.intake()
	if !first.MetadataRefresh || first.Rename || first.EnabledAt == nil || first.EnabledAt.Before(before) {
		t.Fatalf("after first enable = %+v", first)
	}
	// The stored text is fixed-width, so it compares as a string with work_copies.created_at.
	var raw string
	if err := f.repo.DB().
		QueryRow("SELECT intake_enabled_at FROM libraries WHERE id = ?", f.id).
		Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if _, err := time.Parse(works.TimestampFormat, raw); err != nil || len(raw) != len(works.TimestampFormat) {
		t.Fatalf("intake_enabled_at %q is not in works.TimestampFormat: %v", raw, err)
	}
	if _, err := f.svc.Patch(f.id, library.PatchRequest{Rename: &on}); err != nil {
		t.Fatal(err)
	}
	if second := f.intake(); !second.Rename || !second.EnabledAt.Equal(*first.EnabledAt) {
		t.Fatalf("second enable = %+v, want enabled-at %v kept", second, first.EnabledAt)
	}
}

func TestLibraryIntakeDisableIsAlwaysAllowedAndClearsTimeWhenBothOff(t *testing.T) {
	f := newIntakeFixture(t)
	on, off := true, false
	f.scanned(library.ScanCompleted)
	if _, err := f.svc.Patch(f.id, library.PatchRequest{MetadataRefresh: &on, Rename: &on}); err != nil {
		t.Fatal(err)
	}
	f.scanned("failed")
	if _, err := f.svc.Patch(f.id, library.PatchRequest{MetadataRefresh: &off}); err != nil {
		t.Fatal(err)
	}
	if in := f.intake(); in.MetadataRefresh || !in.Rename || in.EnabledAt == nil {
		t.Fatalf("one off = %+v", in)
	}
	// Setting an already-on switch to on is not an enable, so it is not refused.
	if _, err := f.svc.Patch(f.id, library.PatchRequest{Rename: &on}); err != nil {
		t.Fatalf("no-op enable refused: %v", err)
	}
	if _, err := f.svc.Patch(f.id, library.PatchRequest{Rename: &off}); err != nil {
		t.Fatal(err)
	}
	if in := f.intake(); in.MetadataRefresh || in.Rename || in.EnabledAt != nil {
		t.Fatalf("both off = %+v", in)
	}
}

func TestLibraryDeleteRemovesIntakeConfig(t *testing.T) {
	repo, err := sqlite.NewRepository(filepath.Join(t.TempDir(), "intake.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	svc := library.NewService(repo, nil, repo, nil)
	lib, err := repo.CreateLibrary("Music", "/music")
	if err != nil {
		t.Fatal(err)
	}
	on := true
	if err = repo.UpdateLibraryScanState(lib.ID, library.ScanCompleted, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Patch(lib.ID, library.PatchRequest{MetadataRefresh: &on, Rename: &on}); err != nil {
		t.Fatal(err)
	}
	if err = repo.DeleteLibrary(lib.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err = repo.DB().QueryRow(
		"SELECT COUNT(*) FROM libraries WHERE intake_metadata_refresh = 1 OR intake_enabled_at IS NOT NULL",
	).Scan(&n); err != nil || n != 0 {
		t.Fatalf("intake config survived deletion: n=%d err=%v", n, err)
	}
	again, err := repo.CreateLibrary("Music", "/music")
	if err != nil {
		t.Fatal(err)
	}
	if again.Intake.MetadataRefresh || again.Intake.Rename || again.Intake.EnabledAt != nil {
		t.Fatalf("recreated library inherited intake config: %+v", again.Intake)
	}
}

func TestLibraryPatchTouchesOnlyTheSentFieldsAndRefusalChangesNothing(t *testing.T) {
	f := newIntakeFixture(t)
	on, name := true, "renamed"
	// Refused enable: the name sent with it is not applied either.
	if _, err := f.svc.Patch(f.id, library.PatchRequest{Name: &name, Rename: &on}); !errors.Is(
		err, library.ErrIntakeRequiresSuccessfulScan,
	) {
		t.Fatalf("err = %v, want refusal", err)
	}
	if got, _ := f.repo.GetLibrary(f.id); got.Name != "Music" || got.Intake.Rename {
		t.Fatalf("refused patch changed the library: %+v", got)
	}
	f.scanned(library.ScanCompleted)
	// Different switches sent concurrently both survive: each PATCH judges and
	// writes the row it read in its own transaction.
	var wg sync.WaitGroup
	for _, req := range []library.PatchRequest{{MetadataRefresh: &on}, {Rename: &on}, {Name: &name}} {
		wg.Go(func() {
			if _, err := f.svc.Patch(f.id, req); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got, _ := f.repo.GetLibrary(f.id)
	if got.Name != name || !got.Intake.MetadataRefresh || !got.Intake.Rename || got.Intake.EnabledAt == nil {
		t.Fatalf("a concurrent patch lost an update: %+v", got)
	}
}
