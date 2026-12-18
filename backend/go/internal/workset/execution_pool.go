package workset

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"sync"

	"github.com/Clementine33/preen/backend/internal/library"
)

// encodeWindow freezes one library's automatic width for an execution session.
func (s *serviceImpl) encodeWindow(storage library.StorageClass) int {
	if s.encodeConcurrency > 0 {
		return s.encodeConcurrency
	}
	return storage.EncodeWorkers(runtime.NumCPU())
}

// encodeJob is one encode task of one open unit, as delivered to the pool.
type encodeJob struct {
	unit  *openUnit
	index int
}

// openUnit is one prepared-and-uncommitted unit of a running session. Its
// tasks enter the shared pool; it is sealed once delivery ended and every
// delivered task returned, and committable once it also delivered every task
// it declared and none failed.
type openUnit struct {
	mu        sync.Mutex
	prepared  PreparedUnit
	frozen    ExecutionUnit
	reportIdx int
	expected  int
	delivered int
	completed int
	failure   error
	ended     bool
	done      chan struct{}
	sealed    bool
}

// newOpenUnit tracks one prepared unit; expected is fixed before any delivery.
func newOpenUnit(prepared PreparedUnit, frozen ExecutionUnit, reportIdx int) *openUnit {
	return &openUnit{
		prepared:  prepared,
		frozen:    frozen,
		reportIdx: reportIdx,
		expected:  prepared.EncodeTasks(),
		done:      make(chan struct{}),
	}
}

// taskDelivered counts one task handed to the pool.
func (u *openUnit) taskDelivered() {
	u.mu.Lock()
	u.delivered++
	u.mu.Unlock()
}

// endDelivery marks delivery finished, normally or cut short by a stop, and
// seals the unit when nothing is outstanding.
func (u *openUnit) endDelivery() {
	u.mu.Lock()
	u.ended = true
	u.sealLocked()
	u.mu.Unlock()
}

// taskReturned records one task's outcome; the first failure of the unit wins.
// A task that returned because the session stopped still counts as completed,
// so no unit is left unaccounted.
func (u *openUnit) taskReturned(err error) {
	u.mu.Lock()
	u.completed++
	if err != nil && u.failure == nil {
		u.failure = err
	}
	u.sealLocked()
	u.mu.Unlock()
}

// sealLocked closes the unit's done channel once delivery ended and every
// delivered task returned.
func (u *openUnit) sealLocked() {
	if u.sealed || !u.ended || u.completed < u.delivered {
		return
	}
	u.sealed = true
	close(u.done)
}

// committable reports whether the unit may commit: sealed with every declared
// task delivered and none failed. delivered == completed alone would seal
// early — the first task of two returning while the second is undelivered.
func (u *openUnit) committable() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.sealed && u.delivered == u.expected && u.failure == nil
}

// sessionStop is the first real failure of a session: the report entry and
// frozen unit it belongs to, the tracker of that unit when one of its encode
// tasks failed, and the error. A nil error is cooperative cancellation.
type sessionStop struct {
	reportIdx int
	unit      ExecutionUnit
	open      *openUnit
	err       error
	// reported marks a failure whose unit already carries its own final report —
	// a commit that returned its own result — so teardown only finishes the
	// session instead of reporting the unit again.
	reported bool
}

// encodePool is one session's shared pool: N workers pulling encode tasks from
// one FIFO queue in frozen order. Every task and every commit run under the
// shared session context, and the first real failure is recorded once by
// whoever sees it — a worker as much as the coordinator preparing a unit —
// before that context is canceled. No teardown decision depends on the
// coordinator being in a receive: a sibling's failure reaches a commit in
// flight at its next operation boundary.
type encodePool struct {
	ctx    context.Context
	cancel context.CancelFunc
	jobs   chan encodeJob
	wg     sync.WaitGroup

	ex *PlanExecution // for log fields only

	recordOnce sync.Once
	stop       *sessionStop
	stopMu     sync.Mutex
	endOnce    sync.Once
}

// newEncodePool starts the session's workers over one bounded queue; cancel is
// the session's own cancellation, so a stop reaches encoders and the
// committing component alike.
func newEncodePool(
	ctx context.Context,
	cancel context.CancelFunc,
	ex *PlanExecution,
	workers int,
) *encodePool {
	p := &encodePool{
		ex:     ex,
		ctx:    ctx,
		jobs:   make(chan encodeJob, workers),
		cancel: cancel,
	}
	for range workers {
		p.wg.Go(func() {
			for job := range p.jobs {
				p.work(job)
			}
		})
	}
	return p
}

// work runs one delivered task: its result is always accounted for on its
// unit, and a real failure records the session's stop.
func (p *encodePool) work(job encodeJob) {
	err := job.unit.prepared.EncodeTask(p.ctx, job.index)
	warnUnrequestedCancel(p.ctx, p.ex, err)
	job.unit.taskReturned(err)
	if err != nil && !sessionCanceled(p.ctx, err) {
		p.requestStop(sessionStop{
			reportIdx: job.unit.reportIdx,
			unit:      job.unit.frozen,
			open:      job.unit,
			err:       err,
		})
	}
}

// requestStop is the session's one stop entry point: it records the first real
// error with its unit before canceling the shared session context. Later
// failures are ignored, so the first recorded error decides the session and a
// cancellation can never mask it.
func (p *encodePool) requestStop(stop sessionStop) {
	p.recordOnce.Do(func() {
		p.stopMu.Lock()
		p.stop = &stop
		p.stopMu.Unlock()
		p.cancel()
	})
}

// recordedStop is the recorded failure, if any.
func (p *encodePool) recordedStop() *sessionStop {
	p.stopMu.Lock()
	defer p.stopMu.Unlock()
	return p.stop
}

// shutdown closes the queue, cancels the session context and waits for every
// worker — with its encoder child — to return. Nothing staged may be cleaned
// before that.
func (p *encodePool) shutdown() {
	p.endOnce.Do(func() {
		p.cancel()
		close(p.jobs)
		p.wg.Wait()
	})
}

// isCanceled reports whether a task error is the session stopping rather than
// the work failing.
func isCanceled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// sessionRun is one running execution session: its frozen worklist and report,
// the shared encode pool and the bounded window of open units the coordinator
// commits in frozen order.
type sessionRun struct {
	d      *dispatcher
	ex     *PlanExecution
	run    *executionRun
	task   UnitPreparer
	ctx    context.Context
	report []ExecutionComponentView

	pool         *encodePool
	window       int
	open         []*openUnit
	next         int
	pending      *openUnit
	pendingIndex int
}

// settleHead closes the head's boundary. A head whose own operation failed
// enters the session's one stop path — its entry is already its report, so it
// is never discarded — and a stop recorded while it committed ends the session
// with that first error. It reports whether the session ended; otherwise the
// commit cursor moves on.
func (s *sessionRun) settleHead(
	head *openUnit,
	entry *ExecutionComponentView,
	commitErr error,
) bool {
	switch {
	case entry.Status == ExecComponentFailed:
		s.pool.requestStop(sessionStop{
			reportIdx: head.reportIdx,
			unit:      head.frozen,
			err:       NewError(ErrKindInternal, entry.ErrorCode, entry.ErrorMessage, nil),
			reported:  true,
		})
	case commitErr != nil && sessionCanceled(s.ctx, commitErr):
		warnUnrequestedCancel(s.ctx, s.ex, commitErr)
		s.stopSession(*canceledStop())
		return true
	case commitErr != nil:
		// A session-level failure of the commit itself: the entry keeps its own
		// result, so it is reported here.
		code, message := taskFailureOf(commitErr)
		s.stopAfterHead(
			ExecStatusFailed,
			code,
			fmt.Sprintf("component %s: %s", head.frozen.ID, message),
			commitErr,
		)
		return true
	}
	if stop := s.stopNow(); stop != nil {
		s.stopSession(*stop)
		return true
	}
	if entry.Status == ExecComponentCanceled {
		if s.ctx.Err() == nil {
			logUnrequestedCancel(s.ex, NewError(ErrKindInternal, entry.ErrorCode, entry.ErrorMessage, nil))
		}
		status, code, message := cancellationOutcome(s.ctx)
		s.stopAfterHead(status, code, message, nil)
		return true
	}
	return false
}

// prepare opens the next frozen unit into the window: it is registered before
// any of its tasks is delivered, so a stop at any instant has a unit to count
// against and clean, and its tasks enter the shared queue in frozen order. A
// failure is attributed to this unit — never to the head.
func (s *sessionRun) prepare(u ExecutionUnit, reportIdx int) *sessionStop {
	prepared, err := s.task.PrepareUnit(s.ctx, UnitRunInput{
		WorksetRoot: s.run.rootPath,
		Options:     s.run.req.Options,
		Unit:        u,
		Outcome:     s.run.outcomes[u.Index],
	})
	if err != nil {
		if sessionCanceled(s.ctx, err) {
			warnUnrequestedCancel(s.ctx, s.ex, err)
			return canceledStop()
		}
		stop := sessionStop{reportIdx: reportIdx, unit: u, err: err}
		s.pool.requestStop(stop)
		return &stop
	}
	unit := newOpenUnit(prepared, u, reportIdx)
	s.open = append(s.open, unit)
	if unit.expected == 0 {
		unit.endDelivery()
	} else {
		s.pending, s.pendingIndex = unit, 0
	}
	return nil
}

// advance interleaves FIFO delivery and serial admission with head completion.
// A full later queue cannot prevent an already-ready head from committing.
func (s *sessionRun) advance(units []ExecutionUnit) *sessionStop {
	for {
		if stop := s.stopNow(); stop != nil {
			return stop
		}
		var headDone <-chan struct{}
		if len(s.open) > 0 {
			head := s.open[0]
			headDone = head.done
			select {
			case <-headDone:
				if !head.committable() {
					return canceledStop()
				}
				return nil
			default:
			}
		}
		if s.pending == nil && len(s.open) < s.window && s.next < len(units) {
			if stop := s.prepare(units[s.next], s.next); stop != nil {
				return stop
			}
			s.next++
			continue
		}
		var jobs chan encodeJob // nil disables delivery when no job is pending.
		var job encodeJob
		if s.pending != nil {
			jobs = s.pool.jobs
			job = encodeJob{unit: s.pending, index: s.pendingIndex}
		}
		select {
		case <-headDone:
		case jobs <- job:
			job.unit.taskDelivered()
			s.pendingIndex++
			if s.pendingIndex == job.unit.expected {
				job.unit.endDelivery()
				s.pending = nil
			}
		case <-s.ctx.Done():
		}
	}
}

// stopNow is the stop pending at this instant, nil when the session may go on:
// the first real failure, or cooperative cancellation when none was recorded. A
// real error wins even if a cancellation lands in the same window.
func (s *sessionRun) stopNow() *sessionStop {
	if recorded := s.pool.recordedStop(); recorded != nil {
		return recorded
	}
	if s.ctx.Err() != nil {
		return canceledStop()
	}
	return nil
}

// canceledStop leaves classification to the session context.
func canceledStop() *sessionStop { return &sessionStop{} }

// stopSession ends a session that stopped before every unit committed. The
// pool drains first — no staged file is touched while an encoder could still
// be writing it — then the first real failure is reported on its own unit's
// entry, and every unit still open is discarded and stays pending.
func (s *sessionRun) stopSession(observed sessionStop) {
	s.endPending()
	s.pool.shutdown()
	stop := observed
	if recorded := s.pool.recordedStop(); recorded != nil {
		stop = *recorded
	}
	if stop.err == nil {
		s.discardOpen(nil)
		status, code, message := cancellationOutcome(s.ctx)
		s.d.finishExecution(s.ex, status, code, message, nil)
		return
	}
	s.reportFailedUnit(stop)
	s.discardOpen(stop.open)
	entry := &s.report[stop.reportIdx]
	s.d.finishExecution(
		s.ex,
		ExecStatusFailed,
		entry.ErrorCode,
		unitStopMessage(stop.unit, entry),
		stop.err,
	)
}

// stopAfterHead ends a session that stopped at the head's own boundary: the
// head's result is its final report — nothing is discarded for it, since its
// commit was already its own — and every other open unit is discarded and
// stays pending.
func (s *sessionRun) stopAfterHead(status, code, message string, cause error) {
	s.endPending()
	s.pool.shutdown()
	s.discardOpen(nil)
	s.d.finishExecution(s.ex, status, code, message, cause)
}

// reportFailedUnit fills the failing unit's own entry: a unit whose encode
// task failed reports its discarded facts, and one that never prepared takes
// the error's stage and code. Its write failing is logged, not escalated: the
// session is already ending, and the disk state it describes is unchanged.
func (s *sessionRun) reportFailedUnit(stop sessionStop) {
	if stop.reported {
		return
	}
	entry := &s.report[stop.reportIdx]
	var writeErr error
	if stop.open == nil {
		applyPrepareFailure(entry, stop.err)
		writeErr = s.persistEntry(entry, ExecutionUnit{})
	} else {
		writeErr = s.recordUnit(stop.unit, entry, stop.open.prepared.Discard(stop.err), ExecutionUnit{})
	}
	if writeErr != nil {
		slog.Error("failed component could not be recorded",
			"execution_id", s.ex.ExecutionID, "component_id", stop.unit.ID, "err", writeErr)
	}
}

// discardOpen cleans every unit still open, skipping the one the stop already
// reported: its staged temps are removed and it stays pending, since no
// filesystem change happened for it. This deliberately does not apply the
// discarded result as a status — only its facts land: the operations the unit
// never ran, so the report still names the unrun range, and any temp the
// cleanup could not remove, so no leftover is lost.
func (s *sessionRun) discardOpen(except *openUnit) {
	for _, unit := range s.open {
		if unit == except {
			continue
		}
		res := unit.prepared.Discard(nil)
		entry := &s.report[unit.reportIdx]
		entry.Remaining = append(entry.Remaining, res.Remaining...)
		entry.Recovery = append(entry.Recovery, res.Recovery...)
		// These facts exist nowhere else, so they are written here rather than
		// left to a terminal report that no longer exists. A failure is logged
		// and the session still ends.
		if err := s.persistEntry(entry, ExecutionUnit{}); err != nil {
			slog.Error("discarded component could not be recorded",
				"execution_id", s.ex.ExecutionID, "component_id", unit.frozen.ID, "err", err)
		}
	}
}

// recordUnit applies one unit's result to its report entry, syncs the observed
// inventory and persists the result with the next position.
func (s *sessionRun) recordUnit(
	unit ExecutionUnit,
	entry *ExecutionComponentView,
	res UnitResult,
	next ExecutionUnit,
) error {
	applyUnitResult(entry, res)
	s.d.syncUnitInventory(s.run.rootPath, res, entry)
	if entry.InventorySyncError != "" {
		// The files changed on disk but the inventory did not follow; the row is replaced by the next run.
		slog.Warn("execution inventory sync failed", append(executionAttrs(s.ex),
			"component_id", entry.ComponentID, "root_path", entry.RootPath, "err", entry.InventorySyncError)...)
	}
	return s.persistEntry(entry, next)
}

// persistEntry writes one component's current facts, moving the session to the
// given position. The counters are not passed: the repository recomputes them
// from the stored results, so a replay cannot double-count.
func (s *sessionRun) persistEntry(entry *ExecutionComponentView, next ExecutionUnit) error {
	return s.d.persistUnitResult(s.ex, entry, next)
}

// endPending seals a delivery interrupted by teardown; its existing expected
// count prevents this partially delivered unit from becoming committable.
func (s *sessionRun) endPending() {
	if s.pending != nil {
		s.pending.endDelivery()
		s.pending = nil
	}
}
