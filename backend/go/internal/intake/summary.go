package intake

import (
	"log/slog"
	"time"
)

// Result is how a run ended; running while it is in flight.
type Result string

const (
	ResultRunning     Result = "running"
	ResultSucceeded   Result = "succeeded"
	ResultRefused     Result = "refused"
	ResultStopped     Result = "stopped"
	ResultFailed      Result = "failed"
	ResultInterrupted Result = "interrupted"
)

// Phases of the step a running run is in.
const (
	PhasePlanning  = "planning"
	PhaseExecuting = "executing"
	// PhaseWaitingCovers is the wait for the cover deliveries earlier steps
	// queued, before a step that moves directories may start.
	PhaseWaitingCovers = "waiting_covers"
)

// Reason codes the run itself records; Workset errors keep their own codes.
const (
	ReasonRunInProgress     = "RUN_IN_PROGRESS"
	ReasonTooManyCandidates = "TOO_MANY_CANDIDATES"
	ReasonShutdown          = "SHUTDOWN"
	ReasonMemberUnavailable = "MEMBER_UNAVAILABLE"
	ReasonNotPlanned        = "NOT_PLANNED"
	ReasonIgnored           = "IGNORED" // the user ignored the copy during the run
)

// Run is the latest run of one library. Step, Phase, Done and Total show
// the progress while it runs; Passed, Attention and Deferred count how its
// copies were settled once it ended.
type Run struct {
	LibraryID  string
	Result     Result
	ReasonCode string
	WorksetID  string
	Step       string
	Phase      string
	Done       int
	Total      int
	Passed     int
	Attention  int
	Deferred   int
	StartedAt  time.Time
	FinishedAt *time.Time
}

// LastRun returns the library's latest run, nil when it never had one.
func (s *Service) LastRun(libraryID string) (*Run, error) {
	return s.store.GetIntakeRun(libraryID)
}

// Recover marks every run left running by a previous process as interrupted.
// Nothing resumes: the copies it did not settle are still in the ledger.
func (s *Service) Recover() error {
	n, err := s.store.InterruptIntakeRuns(time.Now())
	if err == nil && n > 0 {
		slog.Info("interrupted stale intake runs", "count", n)
	}
	return err
}

func (s *Service) saveAndNotify(run Run) {
	if s.save(run) && s.OnRunChanged != nil {
		s.OnRunChanged(run.LibraryID)
	}
}

func (s *Service) save(run Run) bool {
	saved, err := s.store.SaveIntakeRun(run)
	if err != nil {
		slog.Warn("intake run summary not saved", "library_id", run.LibraryID, "err", err)
		return false
	}
	return saved
}
