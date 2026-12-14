package intake_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/filesystem"
	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/intake"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library/scan"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

// Keep the real merge, slot and workset replacement in the same test.
func (f *fixture) scans(beforeDispatch func()) (*scan.Service, scan.Target) {
	pipeline := inventory.NewPipeline(sqlite.NewScanStaging(f.repo),
		filesystem.WalkRootEntriesParallel, filesystem.WalkFolderEntries, nil)
	entry := inventory.NewService(pipeline, f.repo, f.gate, f.repo.UpdateLibraryScanState)
	service := scan.New(entry, func(id string) {
		if beforeDispatch != nil {
			beforeDispatch()
		}
		f.dispatched = time.Now()
		f.intake.Dispatch(id)
	})
	return service, scan.Target{LibraryID: f.libID, RootPath: filepath.ToSlash(f.root)}
}

func automatic(t *testing.T, service *scan.Service, target scan.Target) {
	t.Helper()
	admitted, err := service.Automatic(t.Context(), target, func() (scan.Batch, error) {
		return scan.Batch{Dirty: []string{""}}, nil
	})
	if !admitted || err != nil {
		t.Fatalf("automatic scan admitted=%t: %v", admitted, err)
	}
}

func TestAutomaticScanPreservesIdleWorksetUntilEnrollment(t *testing.T) {
	f := newFixture(t, []string{noneDir, goneDir}, nil, nil)
	previous := f.run()
	wantRun(t, previous, intake.ResultSucceeded, "")
	if previous.Attention != 2 {
		t.Fatalf("initial run: %+v", previous)
	}
	if err := f.repo.SettleIntake(
		f.libID,
		[]intake.Settlement{{CopyID: f.copies[goneDir], State: "pending"}},
	); err != nil {
		t.Fatal(err)
	}
	userReplaces(t, f.worksets, f.libID, previous.WorksetID)
	userID := f.currentWorksetID()
	draft, err := f.worksets.GetDraft(t.Context(), userID, refresh.Kind)
	if err != nil {
		t.Fatal(err)
	}
	service, target := f.scans(nil)
	automatic(t, service, target)
	current, err := f.worksets.GetDraft(t.Context(), userID, refresh.Kind)
	if err != nil || f.currentWorksetID() != userID || !reflect.DeepEqual(draft, current) {
		t.Fatalf("idle workset changed: %+v, %v", current, err)
	}
	if saved, readErr := f.intake.LastRun(f.libID); readErr != nil || !reflect.DeepEqual(saved, previous) {
		t.Fatalf("summary changed: %+v, %v", saved, readErr)
	}
	if err = os.Mkdir(filepath.Join(f.root, passDir), 0755); err != nil {
		t.Fatal(err)
	}
	automatic(t, service, target)
	got := f.await()
	wantRun(t, got, intake.ResultSucceeded, "")
	if got.WorksetID == userID || got.Passed != 1 || got.Attention != 2 || f.row(goneDir).state != "attention" {
		t.Fatalf("expected new, pending and attention copies together: %+v", got)
	}
}

func TestManualScanRetriesRefusedAutomaticIntake(t *testing.T) {
	f := newFixture(t, []string{noneDir}, nil, nil)
	userReplaces(t, f.worksets, f.libID, "")
	id := f.currentWorksetID()
	if err := os.Mkdir(filepath.Join(f.root, passDir), 0755); err != nil {
		t.Fatal(err)
	}
	// User planning starts after release and before intake replaces the workset.
	service, target := f.scans(func() { f.blockPlanning(id) })
	automatic(t, service, target)
	refused := f.await()
	wantRun(t, refused, intake.ResultRefused, "RECORD_BUSY")
	if _, err := f.repo.DB().Exec("DELETE FROM plan_generations WHERE generation_id = 'gen-user'"); err != nil {
		t.Fatal(err)
	}
	service, target = f.scans(nil)
	automatic(t, service, target)
	saved, err := f.intake.LastRun(f.libID)
	if err != nil || !reflect.DeepEqual(saved, refused) || f.currentWorksetID() != id {
		t.Fatalf("zero-enrollment scan retried refused run: %+v, %v", saved, err)
	}
	err = service.Manual(nil)(t.Context(), target, false, scan.Stream{
		Start: func() error { return nil },
		End: func(_ inventory.Result, err error) {
			if err != nil {
				t.Fatal(err)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := f.await()
	wantRun(t, got, intake.ResultSucceeded, "")
	if got.Passed != 1 || got.Attention != 1 || got.WorksetID == id {
		t.Fatalf("manual retry: %+v", got)
	}
}
