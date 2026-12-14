package intake_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/dirrename"
	"github.com/Clementine33/preen/backend/internal/intake"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
	"github.com/Clementine33/preen/backend/internal/workset"
)

// renamedDir is what the template names passDir once the fake source gave it
// its title.
const renamedDir = "[RJ00000001] fresh"

// stepHooks lets a test act just before the run calls the Workset service.
type stepHooks struct {
	workset.Service

	before func(call, kind string)
}

func (h *stepHooks) StartGeneration(
	ctx context.Context, worksetID, kind string, req workset.StartGenerationRequest,
) (*workset.StartGenerationResult, error) {
	h.before("StartGeneration", kind)
	return h.Service.StartGeneration(ctx, worksetID, kind, req)
}

func (h *stepHooks) StartExecution(
	ctx context.Context, worksetID, kind, planID string, req workset.StartExecutionRequest,
) (*workset.StartExecutionResult, error) {
	h.before("StartExecution", kind)
	return h.Service.StartExecution(ctx, worksetID, kind, planID, req)
}

func newHookedFixture(t *testing.T, names []string, before func(f *fixture, call, kind string)) *fixture {
	t.Helper()
	hooks := &stepHooks{}
	var f *fixture
	f = newFixture(t, names, nil, func(s workset.Service) intake.Worksets {
		hooks.Service = s
		hooks.before = func(call, kind string) { before(f, call, kind) }
		return hooks
	})
	return f
}

func (f *fixture) enableRename() { f.t.Helper(); f.setIntake(true, true) }

func (f *fixture) exists(name string) bool {
	_, err := os.Stat(filepath.Join(f.root, name))
	return err == nil
}

func (f *fixture) setCovers(status string) {
	f.t.Helper()
	if _, err := f.repo.DB().Exec(`UPDATE cover_deliveries SET status = ?`, status); err != nil {
		f.t.Fatal(err)
	}
}

// awaitCoverWait blocks until the run reports it waits for covers, which it
// only does after the metadata execution queued all of them.
func (f *fixture) awaitCoverWait() {
	f.t.Helper()
	eventually(f.t, "the run to wait for covers", func() bool {
		saved, _ := f.intake.LastRun(f.libID)
		return saved != nil && saved.Phase == intake.PhaseWaitingCovers
	})
}

func (f *fixture) copyPath(name string) string {
	f.t.Helper()
	var rel string
	err := f.repo.DB().QueryRow(`SELECT rel_path FROM work_copies WHERE id = ?`, f.copies[name]).Scan(&rel)
	if err != nil {
		f.t.Fatal(err)
	}
	return rel
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for range 400 {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestRunRenamesTheCopiesThatPassedMetadata(t *testing.T) {
	f := newFixture(t, []string{passDir, noneDir}, nil, nil)
	f.enableRename()
	got := f.run()
	wantRun(t, got, intake.ResultSucceeded, "")
	if got.Passed != 1 || got.Attention != 1 || got.Deferred != 0 {
		t.Fatalf("summary = %+v", got)
	}
	if f.row(passDir).ok {
		t.Fatalf("a copy that passed both steps keeps its row: %+v", f.row(passDir))
	}
	if !f.exists(renamedDir) || f.exists(passDir) {
		t.Fatal("the folder was not renamed")
	}
	// The rename moved the path under the copy, whose id the settlement used.
	if f.copyPath(passDir) != renamedDir {
		t.Fatalf("copy path = %q", f.copyPath(passDir))
	}
	// A copy that stopped at metadata keeps that step and is not a rename member.
	if r := f.row(noneDir); !r.ok || r.state != "attention" || r.step != refresh.Kind {
		t.Fatalf("metadata-failed row = %+v", r)
	}
	ws := f.currentWorksetID()
	draft, err := f.worksets.GetDraft(t.Context(), ws, dirrename.Kind)
	if err != nil {
		t.Fatal(err)
	}
	var d dirrename.Draft
	if err = json.Unmarshal(draft.Document, &d); err != nil {
		t.Fatal(err)
	}
	seed, _, _ := (&dirrename.Task{}).SeedDraft(nil)
	var want dirrename.Draft
	_ = json.Unmarshal(seed, &want)
	if !reflect.DeepEqual(d.Common, want.Common) || len(d.Members) != 1 || !d.Members[0].Excluded {
		t.Fatalf("rename draft = %s", draft.Document)
	}
	op, err := f.worksets.GetOperation(t.Context(), ws, dirrename.Kind)
	if err != nil || op.LatestExecution == nil {
		t.Fatalf("rename execution = %+v %v", op, err)
	}
	if saved, _ := f.intake.LastRun(f.libID); saved == nil || saved.Step != dirrename.Kind {
		t.Fatalf("stored summary = %+v", saved)
	}
}

func TestRunWaitsForCoverDeliveriesBeforeRenaming(t *testing.T) {
	f := newFixture(t, []string{passDir}, nil, nil)
	f.enableCoverDownload()
	f.enableRename()
	f.dispatch()
	f.awaitCoverWait()
	saved, _ := f.intake.LastRun(f.libID)
	if saved.Step != dirrename.Kind || saved.Total == 0 || saved.Done != 0 {
		t.Fatalf("waiting summary = %+v", saved)
	}
	if op, err := f.worksets.GetOperation(t.Context(), f.currentWorksetID(), dirrename.Kind); err != nil ||
		op.LatestExecution != nil || !f.exists(passDir) {
		t.Fatalf("rename started while a cover was pending: %+v %v", op, err)
	}
	time.Sleep(50 * time.Millisecond)
	if again, _ := f.intake.LastRun(f.libID); again.Result != intake.ResultRunning {
		t.Fatalf("run ended with a cover pending: %+v", again)
	}
	f.setCovers("failed") // a failed cover does not keep the folder from being renamed
	got := f.await()
	wantRun(t, got, intake.ResultSucceeded, "")
	if got.Passed != 1 {
		t.Fatalf("summary = %+v", got)
	}
	if !f.exists(renamedDir) || f.row(passDir).ok {
		t.Fatal("the copy was not renamed and settled")
	}
}

func TestRunStopsWhenCoversArePendingAgainAtRenameAdmission(t *testing.T) {
	f := newHookedFixture(t, []string{passDir, noneDir}, func(f *fixture, call, kind string) {
		if call == "StartExecution" && kind == dirrename.Kind {
			f.setCovers("pending") // the user retried the covers meanwhile
		}
	})
	f.enableCoverDownload()
	f.enableRename()
	f.dispatch()
	f.awaitCoverWait()
	f.setCovers("succeeded")
	wantRun(t, f.await(), intake.ResultStopped, "COVER_DELIVERY_PENDING")
	if r := f.row(passDir); !r.ok || r.state != "pending" || r.step != "" {
		t.Fatalf("the copy the run could not judge must stay pending: %+v", r)
	}
	if !f.exists(passDir) || f.exists(renamedDir) {
		t.Fatal("a folder was renamed")
	}
	// What was judged before the stop stays judged.
	if r := f.row(noneDir); r.state != "attention" || r.step != refresh.Kind {
		t.Fatalf("metadata-failed row = %+v", r)
	}
}

func TestStoppedRunSetsUnjudgedAttentionCopiesBackToPending(t *testing.T) {
	f := newHookedFixture(t, []string{passDir}, func(f *fixture, call, kind string) {
		if call == "StartExecution" && kind == dirrename.Kind {
			f.setCovers("pending")
		}
	})
	f.enableCoverDownload()
	f.enableRename()
	if _, err := f.repo.DB().Exec(
		"UPDATE intake_ledger SET state = 'attention', step = ?, reason_code = 'TARGET_EXISTS'", dirrename.Kind,
	); err != nil {
		t.Fatal(err)
	}
	f.dispatch()
	f.awaitCoverWait()
	f.setCovers("succeeded")
	got := f.await()
	wantRun(t, got, intake.ResultStopped, "COVER_DELIVERY_PENDING")
	if r := f.row(passDir); !r.ok || r.state != "pending" || r.step != "" || r.reason != "" || got.Deferred != 1 {
		t.Fatalf("a copy the stopped run did not judge keeps its old attention: %+v %+v", r, got)
	}
}

func TestCopyIgnoredDuringTheCoverWaitIsNotRenamed(t *testing.T) {
	f := newFixture(t, []string{passDir}, nil, nil)
	f.enableCoverDownload()
	f.enableRename()
	f.dispatch()
	f.awaitCoverWait()
	if err := library.NewService(f.repo, nil, f.repo, nil).IgnoreIntakeCopy(f.libID, f.copies[passDir]); err != nil {
		t.Fatal(err)
	}
	f.setCovers("succeeded")
	got := f.await()
	wantRun(t, got, intake.ResultSucceeded, "")
	if got.Passed != 0 || got.Attention != 0 || got.Deferred != 0 {
		t.Fatalf("an ignored copy was counted: %+v", got)
	}
	op, err := f.worksets.GetOperation(t.Context(), f.currentWorksetID(), dirrename.Kind)
	if err != nil || op.LatestExecution != nil || !f.exists(passDir) || f.exists(renamedDir) {
		t.Fatalf("the ignored copy was renamed: %+v %v", op, err)
	}
	if f.row(passDir).ok {
		t.Fatal("the settlement recreated an ignored row")
	}
}

func TestRenameOnlyPlansFromExistingMetadata(t *testing.T) {
	f := newFixture(t, []string{passDir, noneDir}, nil, nil)
	f.setIntake(false, true)
	title := "fresh"
	if _, err := works.NewService(f.repo, nil, nil, nil, "").Import("RJ00000001", works.ImportRequest{
		Core: &works.ImportCore{Source: "dlsite", FetchedAt: "2020-01-01T00:00:00.000000000Z", Title: &title},
	}); err != nil {
		t.Fatal(err)
	}
	got := f.run()
	wantRun(t, got, intake.ResultSucceeded, "")
	if got.Passed != 1 || got.Attention != 1 {
		t.Fatalf("summary = %+v", got)
	}
	if !f.exists(renamedDir) || f.row(passDir).ok {
		t.Fatal("the copy with metadata was not renamed and settled")
	}
	r := f.row(noneDir)
	if !r.ok || r.state != "attention" || r.step != dirrename.Kind || r.reason != "METADATA_MISSING" {
		t.Fatalf("missing metadata row = %+v", r)
	}
	ws := f.currentWorksetID()
	if op, err := f.worksets.GetOperation(t.Context(), ws, refresh.Kind); err != nil || op.LatestExecution != nil {
		t.Fatalf("a rename-only run executed the metadata step: %+v %v", op, err)
	}
}

func TestRenameBlockedReasonIsRecordedAgainstTheRenameStep(t *testing.T) {
	f := newHookedFixture(t, []string{passDir}, func(f *fixture, call, kind string) {
		if call == "StartGeneration" && kind == dirrename.Kind {
			// After metadata: another folder took the target name.
			if err := os.Mkdir(filepath.Join(f.root, renamedDir), 0o755); err != nil {
				f.t.Error(err)
			}
		}
	})
	f.enableRename()
	got := f.run()
	wantRun(t, got, intake.ResultSucceeded, "")
	if got.Attention != 1 {
		t.Fatalf("summary = %+v", got)
	}
	if r := f.row(passDir); !r.ok || r.state != "attention" || r.step != dirrename.Kind || r.reason != "TARGET_EXISTS" {
		t.Fatalf("blocked row = %+v", r)
	}
	if !f.exists(passDir) {
		t.Fatal("a blocked folder was renamed")
	}
}

func TestRenameDefersWhenTheFolderVanishesBetweenSteps(t *testing.T) {
	f := newHookedFixture(t, []string{passDir}, func(f *fixture, call, kind string) {
		if call == "StartGeneration" && kind == dirrename.Kind {
			if err := os.Remove(filepath.Join(f.root, passDir)); err != nil {
				f.t.Error(err)
			}
		}
	})
	f.enableRename()
	got := f.run()
	wantRun(t, got, intake.ResultSucceeded, "")
	if got.Deferred != 1 {
		t.Fatalf("summary = %+v", got)
	}
	if r := f.row(passDir); !r.ok || r.state != "pending" || r.step != dirrename.Kind || r.reason != "SOURCE_MISSING" {
		t.Fatalf("deferred row = %+v", r)
	}
	if op, err := f.worksets.GetOperation(t.Context(), f.currentWorksetID(), dirrename.Kind); err != nil ||
		op.LatestExecution != nil {
		t.Fatalf("execution started for an empty pass set: %+v %v", op, err)
	}
}

// admissionHooks lets a test act at the last read before a step's execution is
// admitted: the first GetOperation after the step's generation started.
type admissionHooks struct {
	workset.Service

	afterGeneration bool
	beforeAdmission func()
	startExecution  error
}

func (h *admissionHooks) StartGeneration(
	ctx context.Context, worksetID, kind string, req workset.StartGenerationRequest,
) (*workset.StartGenerationResult, error) {
	h.afterGeneration = true
	return h.Service.StartGeneration(ctx, worksetID, kind, req)
}

func (h *admissionHooks) GetOperation(ctx context.Context, worksetID, kind string) (*workset.OperationView, error) {
	op, err := h.Service.GetOperation(ctx, worksetID, kind)
	if h.afterGeneration && h.beforeAdmission != nil {
		h.afterGeneration = false
		h.beforeAdmission()
	}
	return op, err
}

func (h *admissionHooks) StartExecution(
	ctx context.Context, worksetID, kind, planID string, req workset.StartExecutionRequest,
) (*workset.StartExecutionResult, error) {
	if h.startExecution != nil {
		return nil, h.startExecution
	}
	return h.Service.StartExecution(ctx, worksetID, kind, planID, req)
}

func newAdmissionFixture(t *testing.T, names []string) (*fixture, *admissionHooks) {
	t.Helper()
	hooks := &admissionHooks{}
	f := newFixture(t, names, nil, func(s workset.Service) intake.Worksets { hooks.Service = s; return hooks })
	return f, hooks
}

func TestCopyIgnoredJustBeforeAdmissionIsNotExecuted(t *testing.T) {
	f, hooks := newAdmissionFixture(t, []string{passDir})
	hooks.beforeAdmission = func() {
		svc := library.NewService(f.repo, nil, f.repo, nil)
		if err := svc.IgnoreIntakeCopy(f.libID, f.copies[passDir]); err != nil {
			t.Error(err)
		}
	}
	got := f.run()
	wantRun(t, got, intake.ResultSucceeded, "")
	if got.Passed != 0 || got.Attention != 0 || got.Deferred != 0 {
		t.Fatalf("an ignored copy was counted: %+v", got)
	}
	if op, err := f.worksets.GetOperation(t.Context(), f.currentWorksetID(), refresh.Kind); err != nil ||
		op.LatestExecution != nil {
		t.Fatalf("the ignored copy was executed: %+v %v", op, err)
	}
}

func TestFailedAdmissionKeepsTheVerdictsPlanningAlreadyGave(t *testing.T) {
	f, hooks := newAdmissionFixture(t, []string{passDir, noneDir})
	f.setIntake(false, true)
	title := "fresh"
	if _, err := works.NewService(f.repo, nil, nil, nil, "").Import("RJ00000001", works.ImportRequest{
		Core: &works.ImportCore{Source: "dlsite", FetchedAt: "2020-01-01T00:00:00.000000000Z", Title: &title},
	}); err != nil {
		t.Fatal(err)
	}
	hooks.startExecution = workset.NewError(workset.ErrKindConflict, "COVER_DELIVERY_PENDING", "covers pending", nil)
	got := f.run()
	wantRun(t, got, intake.ResultStopped, "COVER_DELIVERY_PENDING")
	// The plan judged noneDir attention (no metadata) before the admission failed.
	r := f.row(noneDir)
	if !r.ok || r.state != "attention" || r.step != dirrename.Kind || r.reason != "METADATA_MISSING" {
		t.Fatalf("the plan's attention verdict was wiped: %+v", r)
	}
	if r = f.row(passDir); !r.ok || r.state != "pending" || r.step != "" || r.reason != "" {
		t.Fatalf("the unjudged copy must go back to pending: %+v", r)
	}
	if got.Attention != 1 || got.Deferred != 1 || got.Passed != 0 {
		t.Fatalf("summary = %+v", got)
	}
}
