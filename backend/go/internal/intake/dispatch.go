package intake

import (
	"log/slog"
	"time"
)

// activeRun is a run in flight: its library switches as read at start, and its
// summary, which only the run's own goroutine changes.
type activeRun struct {
	steps []step
	// cands are the unfinished copies read when the run started.
	cands []Candidate
	sum   Run
	// executions are the sessions this run started; their cover deliveries must
	// end before a later step moves directories.
	executions []string
}

// Dispatch starts a run for the library in the background. The caller is the
// scan entry point, after the scan released its admission slot. Starting is
// synchronous so the running summary is visible before the scan response is
// read; the run itself is not. A library with no enabled step, no unfinished
// copy (so a first scan, whose ledger is still empty, never runs) or a run
// already in flight starts nothing, and a run that starts nothing writes no
// summary.
func (s *Service) Dispatch(libraryID string) {
	if s.ctx.Err() != nil {
		return
	}
	r, refused := s.start(libraryID)
	if r == nil {
		if refused != nil {
			slog.Warn("intake run refused", "library_id", libraryID, "reason_code", refused.ReasonCode)
		}
		return
	}
	// WaitGroup.Add must not race Wait: register under the lock Wait closes.
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		s.finish(r, outcome{result: ResultStopped, code: ReasonShutdown})
		return
	}
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		s.finish(r, s.execute(r))
	}()
}

// Wait blocks until every dispatched run has finished; call it after the
// context ended.
func (s *Service) Wait() {
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
	s.wg.Wait()
}

// start claims the library for a run, then reads the unfinished copies, so the
// snapshot cannot predate a run that settled while this one waited, and records
// the run as running. It returns the refusal instead when a run is already in
// flight; that refusal is not stored, because the stored summary belongs to the
// run in flight. A read that fails or finds nothing releases the claim and
// writes no summary.
func (s *Service) start(libraryID string) (*activeRun, *Run) {
	lib, err := s.store.GetLibrary(libraryID)
	if err != nil {
		slog.Warn("intake run not started", "library_id", libraryID, "err", err)
		return nil, nil
	}
	steps := enabledSteps(lib.Intake)
	if len(steps) == 0 {
		return nil, nil
	}
	now := time.Now()
	s.mu.Lock()
	if s.active[libraryID] {
		s.mu.Unlock()
		return nil, &Run{
			LibraryID: libraryID, Result: ResultRefused, ReasonCode: ReasonRunInProgress,
			StartedAt: now, FinishedAt: &now,
		}
	}
	s.active[libraryID] = true
	s.mu.Unlock()
	cands, err := s.store.IntakeCandidates(libraryID)
	if err != nil || len(cands) == 0 { // nothing unfinished: no summary, and the user's Workset stays
		if err != nil {
			slog.Error("intake candidates not read", "library_id", libraryID, "err", err)
		}
		s.release(libraryID)
		return nil, nil
	}
	r := &activeRun{steps: steps, cands: cands, sum: Run{LibraryID: libraryID, Result: ResultRunning, StartedAt: now}}
	s.saveAndNotify(r.sum)
	return r, nil
}

func (s *Service) release(libraryID string) {
	s.mu.Lock()
	delete(s.active, libraryID)
	s.mu.Unlock()
}

// finish records how the run ended and frees the library for the next one.
func (s *Service) finish(r *activeRun, o outcome) Run {
	now := time.Now()
	r.sum.Result, r.sum.ReasonCode, r.sum.FinishedAt = o.result, o.code, &now
	r.sum.Phase = ""
	s.saveAndNotify(r.sum)
	s.release(r.sum.LibraryID)
	return r.sum
}
