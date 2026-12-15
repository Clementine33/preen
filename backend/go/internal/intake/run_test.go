package intake_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/intake"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
	"github.com/Clementine33/preen/backend/internal/workset"
)

const (
	passDir = "RJ00000001 a" // the fake source knows this work: core arrives
	noneDir = "RJ00000002 b" // the source has nothing: no core afterwards
	goneDir = "RJ00000003 c" // removed from disk after the scan
)

func wantRun(t *testing.T, got *intake.Run, result intake.Result, code string) {
	t.Helper()
	if got == nil || got.Result != result || got.ReasonCode != code {
		t.Fatalf("run = %+v, want %s %q", got, result, code)
	}
}

func TestRunSettlesLedgerFromVerdicts(t *testing.T) {
	f := newFixture(t, []string{passDir, noneDir, goneDir}, nil, nil)
	if err := os.Remove(filepath.Join(f.root, goneDir)); err != nil {
		t.Fatal(err)
	}
	got := f.run()
	wantRun(t, got, intake.ResultSucceeded, "")
	if got.Passed != 1 || got.Attention != 1 || got.Deferred != 1 ||
		got.WorksetID != f.currentWorksetID() || got.FinishedAt == nil {
		t.Fatalf("summary = %+v", got)
	}
	if r := f.row(passDir); r.ok {
		t.Fatalf("a copy that passed every enabled step keeps its row: %+v", r)
	}
	if r := f.row(noneDir); !r.ok || r.state != "attention" || r.step != refresh.Kind || r.reason == "" {
		t.Fatalf("attention row = %+v", r)
	}
	if r := f.row(goneDir); !r.ok || r.state != "pending" || r.step != refresh.Kind || r.reason != "SOURCE_MISSING" {
		t.Fatalf("deferred row = %+v", r)
	}
	if saved, err := f.intake.LastRun(f.libID); err != nil || saved == nil || saved.Result != intake.ResultSucceeded {
		t.Fatalf("stored summary = %+v %v", saved, err)
	}
	// Attention is re-evaluated by the next run, and a run with nothing left
	// to do leaves the user's Workset alone.
	if again := f.run(); again.Result != intake.ResultSucceeded || again.Attention != 1 {
		t.Fatalf("second run = %+v", again)
	}
}

func TestRunWithNoPassingMemberStartsNoExecution(t *testing.T) {
	f := newFixture(t, []string{goneDir}, nil, nil)
	if err := os.Remove(filepath.Join(f.root, goneDir)); err != nil {
		t.Fatal(err)
	}
	wantRun(t, f.run(), intake.ResultSucceeded, "")
	op, err := f.worksets.GetOperation(t.Context(), f.currentWorksetID(), refresh.Kind)
	if err != nil || op.LatestExecution != nil {
		t.Fatalf("execution started for an empty pass set: %+v %v", op, err)
	}
	if r := f.row(goneDir); r.state != "pending" || r.reason != "SOURCE_MISSING" {
		t.Fatalf("row = %+v", r)
	}
}

func TestRunWithNothingUnfinishedKeepsTheUsersWorkset(t *testing.T) {
	f := newFixture(t, []string{passDir}, nil, nil)
	userReplaces(t, f.worksets, f.libID, "")
	before := f.currentWorksetID()
	if _, err := f.repo.DB().Exec("DELETE FROM intake_ledger"); err != nil {
		t.Fatal(err)
	}
	f.dispatch()
	f.intake.Wait()
	if saved, _ := f.intake.LastRun(f.libID); saved != nil {
		t.Fatalf("a run with no candidates stored a summary: %+v", saved)
	}
	if f.currentWorksetID() != before {
		t.Fatal("a run with no candidates replaced the Workset")
	}
}

func TestRunRefusedWhileARunIsInProgress(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	block := func(ctx context.Context, in workset.BatchExecutionInput) error {
		once.Do(func() { close(started) })
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
		return nil
	}
	f := newFixture(t, []string{passDir}, block, nil)
	f.dispatch()
	<-started
	f.intake.Dispatch(f.libID) // refused: nothing is stored for it, and it does not move the await mark
	var saved *intake.Run
	for range 200 { // the executing phase is recorded just after the session starts
		if saved, _ = f.intake.LastRun(f.libID); saved != nil && saved.Phase == intake.PhaseExecuting {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if saved == nil || saved.Result != intake.ResultRunning || saved.Step != refresh.Kind ||
		saved.Phase != intake.PhaseExecuting || saved.Total != 1 {
		t.Fatalf("the running summary belongs to the run in flight: %+v", saved)
	}
	if !f.row(passDir).ok {
		t.Fatal("a refused run changed the ledger")
	}
	close(release)
	first := f.await()
	if first.Result == intake.ResultRefused {
		t.Fatalf("first run = %+v", first)
	}
	// The copy is still unfinished (the blocked executor fetched nothing), so
	// the next dispatch must start a run of its own.
	if !f.row(passDir).ok {
		t.Fatal("the fixture left no unfinished copy for a second run")
	}
	second := f.run()
	if second.Result == intake.ResultRefused || !second.StartedAt.After(first.StartedAt) {
		t.Fatalf("the library stayed claimed after its run ended: %+v then %+v", first, second)
	}
}

func TestRunRefusedWhileTheWorksetHasAnActiveSession(t *testing.T) {
	f := newFixture(t, []string{passDir}, nil, nil)
	userReplaces(t, f.worksets, f.libID, "")
	id := f.currentWorksetID()
	f.blockPlanning(id)
	got := f.run()
	wantRun(t, got, intake.ResultRefused, "RECORD_BUSY")
	if f.currentWorksetID() != id || !f.row(passDir).ok {
		t.Fatal("a refused run replaced the Workset or touched the ledger")
	}
	if saved, _ := f.intake.LastRun(f.libID); saved == nil || saved.Result != intake.ResultRefused {
		t.Fatalf("refusal not recorded: %+v", saved)
	}
}

// blockPlanning leaves a running planning session on the record.
func (f *fixture) blockPlanning(worksetID string) {
	f.t.Helper()
	if _, err := f.repo.DB().Exec(`
		INSERT INTO plan_generations (generation_id, workset_id, operation_type, status, created_at)
		VALUES ('gen-user', ?, ?, 'running', '2026-01-01T00:00:00Z')`, worksetID, refresh.Kind); err != nil {
		f.t.Fatal(err)
	}
}

func TestRunRefusedWhileCoverDeliveriesArePending(t *testing.T) {
	f := newFixture(t, []string{passDir, noneDir}, nil, nil)
	f.enableCoverDownload()
	first := f.run()
	wantRun(t, first, intake.ResultSucceeded, "")
	current := f.currentWorksetID()
	pending := func() int {
		var n int
		if err := f.repo.DB().QueryRow(`SELECT COUNT(*) FROM cover_deliveries WHERE status IN ('pending','running')`).
			Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if pending() == 0 {
		t.Fatal("the fixture queued no cover delivery")
	}
	wantRun(t, f.run(), intake.ResultRefused, "RECORD_COVERS_PENDING")
	if f.currentWorksetID() != current || pending() == 0 {
		t.Fatal("the refused replacement retired the Workset or canceled its cover deliveries")
	}
	if !f.row(noneDir).ok {
		t.Fatal("the refused run dropped its copy from the ledger")
	}
}

// replacingWorksets lets the user replace the Workset at one chosen call.
type replacingWorksets struct {
	workset.Service

	t        *testing.T
	onCreate bool
	onStart  bool
	libID    string
}

func (w *replacingWorksets) CreateCurrentWorkset(
	ctx context.Context, req workset.CreateCurrentRequest,
) (*workset.CreateCurrentResult, error) {
	if w.onCreate {
		userReplaces(w.t, w.Service, w.libID, req.ExpectedCurrentID)
	}
	return w.Service.CreateCurrentWorkset(ctx, req)
}

func (w *replacingWorksets) StartExecution(
	ctx context.Context, worksetID, kind, planID string, req workset.StartExecutionRequest,
) (*workset.StartExecutionResult, error) {
	if w.onStart {
		userReplaces(w.t, w.Service, w.libID, worksetID)
	}
	return w.Service.StartExecution(ctx, worksetID, kind, planID, req)
}

func TestRunRefusedWhenTheUserReplacedTheWorksetFirst(t *testing.T) {
	wrapper := &replacingWorksets{t: t, onCreate: true}
	f := newFixture(
		t,
		[]string{passDir},
		nil,
		func(s workset.Service) intake.Worksets { wrapper.Service = s; return wrapper },
	)
	wrapper.libID = f.libID
	wantRun(t, f.run(), intake.ResultRefused, "RECORD_REPLACED")
	if !f.row(passDir).ok {
		t.Fatal("ledger changed")
	}
}

func TestRunStopsWhenTheWorksetIsReplacedMidRun(t *testing.T) {
	wrapper := &replacingWorksets{t: t, onStart: true}
	f := newFixture(
		t,
		[]string{passDir, noneDir},
		nil,
		func(s workset.Service) intake.Worksets { wrapper.Service = s; return wrapper },
	)
	wrapper.libID = f.libID
	got := f.run()
	wantRun(t, got, intake.ResultStopped, "WORKSET_NOT_FOUND")
	for _, name := range []string{passDir, noneDir} {
		if r := f.row(name); !r.ok || r.state != "pending" {
			t.Fatalf("%s must stay pending: %+v", name, r)
		}
	}
}

type oversizedLedger struct{ intake.Store }

func (oversizedLedger) IntakeCandidates(string) ([]intake.Candidate, error) {
	return make([]intake.Candidate, workset.MaxMembers+1), nil
}

func TestRunRefusesMoreCandidatesThanWorksetMembers(t *testing.T) {
	f := newFixture(t, []string{passDir}, nil, nil)
	svc := intake.NewService(t.Context(), oversizedLedger{f.repo}, nil)
	var events []intake.Result
	svc.OnRunChanged = func(id string) {
		run, err := svc.LastRun(id)
		if id != f.libID || err != nil || run == nil {
			t.Errorf("notification for %q: run = %+v, err = %v", id, run, err)
			return
		}
		events = append(events, run.Result)
	}
	svc.Dispatch(f.libID)
	svc.Wait()
	if !slices.Equal(events, []intake.Result{intake.ResultRunning, intake.ResultRefused}) {
		t.Errorf("saved refusal notifications = %v", events)
	}
	got, err := svc.LastRun(f.libID)
	if err != nil {
		t.Fatal(err)
	}
	wantRun(t, got, intake.ResultRefused, intake.ReasonTooManyCandidates)
}

func TestUnsavedRefusalDoesNotNotify(t *testing.T) {
	for _, cause := range []string{"deleted library", "write failure"} {
		t.Run(cause, func(t *testing.T) {
			f := newFixture(t, []string{passDir}, nil, nil)
			svc := intake.NewService(t.Context(), oversizedLedger{f.repo}, nil)
			events := 0
			svc.OnRunChanged = func(id string) {
				events++
				if events != 1 {
					return
				}
				if cause == "deleted library" {
					if err := f.repo.DeleteLibrary(id); err != nil {
						t.Fatal(err)
					}
					return
				}
				if _, err := f.repo.DB().Exec(`CREATE TRIGGER fail_run BEFORE INSERT ON intake_run
					BEGIN SELECT RAISE(ABORT, 'write failed'); END`); err != nil {
					t.Fatal(err)
				}
			}
			svc.Dispatch(f.libID)
			svc.Wait()
			if events != 1 {
				t.Errorf("got %d notifications, want only the start", events)
			}
			saved, err := f.repo.SaveIntakeRun(intake.Run{
				LibraryID: f.libID, Result: intake.ResultRefused, StartedAt: time.Now(),
			})
			if saved || (err != nil) != (cause == "write failure") {
				t.Fatalf("saved = %v, err = %v", saved, err)
			}
		})
	}
}

func TestRecoverMarksARunningSummaryInterrupted(t *testing.T) {
	f := newFixture(t, []string{passDir, noneDir}, nil, nil)
	if _, err := f.repo.DB().Exec(
		"UPDATE intake_ledger SET state = 'attention', step = ?, reason_code = 'X' WHERE copy_id = ?",
		refresh.Kind, f.copies[noneDir],
	); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.SaveIntakeRun(intake.Run{
		LibraryID: f.libID, Result: intake.ResultRunning, Step: refresh.Kind, Phase: intake.PhaseExecuting,
		StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.intake.Recover(); err != nil {
		t.Fatal(err)
	}
	got, err := f.intake.LastRun(f.libID)
	if err != nil || got == nil || got.Result != intake.ResultInterrupted || got.FinishedAt == nil || got.Phase != "" {
		t.Fatalf("summary = %+v %v", got, err)
	}
	// The interrupted run settled nothing, so its old attention reason is stale.
	if r := f.row(noneDir); !r.ok || r.state != "pending" || r.step != "" || r.reason != "" {
		t.Fatalf("attention row after an interrupted run = %+v", r)
	}
}

// claimGate blocks the first candidate read until released and counts the reads.
type claimGate struct {
	intake.Store

	mu      sync.Mutex
	reads   int
	entered chan struct{}
	release chan struct{}
}

func (g *claimGate) IntakeCandidates(libraryID string) ([]intake.Candidate, error) {
	g.mu.Lock()
	g.reads++
	first := g.reads == 1
	g.mu.Unlock()
	cands, err := g.Store.IntakeCandidates(libraryID)
	if first {
		close(g.entered)
		<-g.release
	}
	return cands, err
}

func TestDispatchReadsCandidatesUnderTheLibraryClaim(t *testing.T) {
	f := newFixture(t, []string{passDir}, nil, nil)
	gate := &claimGate{Store: f.repo, entered: make(chan struct{}), release: make(chan struct{})}
	svc := intake.NewService(t.Context(), gate, f.worksets)
	var events []intake.Run
	svc.OnRunChanged = func(id string) {
		run, err := svc.LastRun(id)
		if err != nil || run == nil || id != f.libID {
			t.Errorf("notification for %q: run = %+v, err = %v", id, run, err)
			return
		}
		events = append(events, *run)
	}
	svc.SetPoll(5 * time.Millisecond)
	done := make(chan struct{})
	go func() { svc.Dispatch(f.libID); close(done) }()
	<-gate.entered // the first dispatch holds a candidate snapshot
	svc.Dispatch(f.libID)
	gate.mu.Lock()
	reads := gate.reads
	gate.mu.Unlock()
	close(gate.release)
	<-done
	svc.Wait()
	if len(events) != 3 ||
		events[0].Result != intake.ResultRunning || events[0].WorksetID != "" ||
		events[1].Result != intake.ResultRunning || events[1].WorksetID == "" || events[1].Phase != "" ||
		events[2].Result != intake.ResultSucceeded || events[2].WorksetID != events[1].WorksetID {
		t.Errorf("notifications including concurrent dispatch = %v", events)
	}
	if reads != 1 {
		t.Fatalf("a second dispatch read its own snapshot while the first held the claim: %d reads", reads)
	}
	if got, _ := svc.LastRun(f.libID); got == nil || got.Result == intake.ResultRefused {
		t.Fatalf("the first dispatch lost its run: %+v", got)
	}
}

func TestDispatchRunsInTheBackgroundOnlyWhenAStepIsEnabled(t *testing.T) {
	f := newFixture(t, []string{passDir}, nil, nil)
	f.dispatch()
	f.intake.Wait()
	if got, _ := f.intake.LastRun(f.libID); got == nil || got.Result != intake.ResultSucceeded {
		t.Fatalf("dispatched run = %+v", got)
	}
	off := false
	if _, err := library.NewService(f.repo, nil, f.repo, nil).
		Patch(f.libID, library.PatchRequest{MetadataRefresh: &off, Rename: &off}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.SaveIntakeRun(
		intake.Run{LibraryID: f.libID, Result: intake.ResultFailed, StartedAt: time.Now()},
	); err != nil {
		t.Fatal(err)
	}
	f.dispatch()
	f.intake.Wait()
	if got, _ := f.intake.LastRun(f.libID); got.Result != intake.ResultFailed {
		t.Fatalf("a library with every step off started a run: %+v", got)
	}
}

func TestDispatchWithAnEnabledSwitchButNoUnfinishedCopyStartsNothing(t *testing.T) {
	f := newFixture(t, []string{passDir}, nil, nil)
	if _, err := f.repo.DB().Exec("DELETE FROM intake_ledger"); err != nil {
		t.Fatal(err)
	}
	f.dispatch() // starting is synchronous, so a run that started nothing needs no Wait
	var n int
	if err := f.repo.DB().QueryRow("SELECT COUNT(*) FROM intake_run").Scan(&n); err != nil || n != 0 {
		t.Fatalf("summary rows = %d %v, want none", n, err)
	}
	if f.currentWorksetID() != "" {
		t.Fatal("a run with no candidates created a Workset")
	}
	f.enroll(f.copies[passDir]) // the empty read must not leave the library claimed
	wantRun(t, f.run(), intake.ResultSucceeded, "")
}
