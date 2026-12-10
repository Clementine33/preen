package intake

import (
	"context"
	"fmt"
	"time"

	"github.com/Clementine33/preen/backend/internal/workset"
)

// runStep plans the step's Operation over the members, executes only the
// members the plan judged pass, and returns every member's verdict: the plan
// verdict for the rest, the execution verdict for those it ran. An empty pass
// set skips execution; an empty MemberIDs would mean the whole plan. A failure
// after planning returns the verdicts obtained so far with the error. The
// excluded members, which an earlier step did not pass, are marked in the
// Operation's own draft first so they take no part in this step's planning.
func (s *Service) runStep(
	ctx context.Context, r *activeRun, st step, members []member, excluded []string,
) (map[string]workset.MemberVerdict, error) {
	ws := r.sum.WorksetID
	r.progress(s, st.kind, PhasePlanning, 0, len(members))
	if err := s.excludeMembers(ctx, ws, st, excluded); err != nil {
		return nil, err
	}
	op, err := s.worksets.GetOperation(ctx, ws, st.kind)
	if err != nil {
		return nil, err
	}
	gen, err := s.worksets.StartGeneration(ctx, ws, st.kind, workset.StartGenerationRequest{IfMatchVersion: op.Version})
	if err != nil {
		return nil, err
	}
	planID, err := s.awaitPlan(ctx, r, st, gen, len(members))
	if err != nil {
		return nil, err
	}
	plan, err := s.worksets.PlanVerdicts(ctx, ws, st.kind, planID)
	if err != nil {
		return nil, err
	}
	verdicts := make(map[string]workset.MemberVerdict, len(members))
	var pass []string
	for _, m := range members {
		v, ok := plan[m.memberID]
		switch {
		case !ok:
			verdicts[m.memberID] = workset.MemberVerdict{Verdict: workset.VerdictDefer, ReasonCode: ReasonNotPlanned}
		case v.Verdict == workset.VerdictPass:
			pass = append(pass, m.memberID)
		default:
			verdicts[m.memberID] = v
		}
	}
	if len(pass) == 0 {
		return verdicts, nil
	}
	// From here an error returns the verdicts already obtained; the caller
	// settles them and resets only the members still unjudged.
	if err = s.awaitCovers(ctx, r, st); err != nil {
		return verdicts, err
	}
	if op, err = s.worksets.GetOperation(ctx, ws, st.kind); err != nil {
		return verdicts, err
	}
	// The cover wait can be long: a copy the user ignored meanwhile is not
	// executed. The check sits right before admission to keep its window small.
	// shortcut: a copy ignored between this check and StartExecution is still
	// executed (microseconds); upgrade by passing a ledger check into the
	// Workset's admission transaction if that ever matters, which today would
	// make workset depend on the ledger (ADR 0004/0007).
	if pass, err = s.dropIgnored(r, members, pass, verdicts); err != nil {
		return verdicts, err
	}
	if len(pass) == 0 {
		return verdicts, nil
	}
	started, err := s.worksets.StartExecution(ctx, ws, st.kind, planID,
		workset.StartExecutionRequest{IfMatchVersion: op.Version, MemberIDs: pass})
	if err != nil {
		return verdicts, err
	}
	execID := started.Execution.ExecutionID
	r.executions = append(r.executions, execID)
	r.progress(s, st.kind, PhaseExecuting, 0, len(pass))
	if err = s.awaitExecution(ctx, r, st, execID, len(pass)); err != nil {
		return verdicts, err
	}
	done, err := s.worksets.ExecutionVerdicts(ctx, ws, st.kind, execID)
	if err != nil {
		return verdicts, err
	}
	for _, id := range pass {
		v, ok := done[id]
		if !ok {
			v = workset.MemberVerdict{Verdict: workset.VerdictDefer, ReasonCode: workset.VerdictReasonNotRun}
		}
		verdicts[id] = v
	}
	return verdicts, nil
}

// dropIgnored removes from pass the members whose ledger row is gone and records
// them as deferred; the settlement does not recreate a row.
func (s *Service) dropIgnored(
	r *activeRun, members []member, pass []string, verdicts map[string]workset.MemberVerdict,
) ([]string, error) {
	cands, err := s.store.IntakeCandidates(r.sum.LibraryID)
	if err != nil {
		return nil, err
	}
	live := make(map[string]bool, len(cands))
	for _, c := range cands {
		live[c.CopyID] = true
	}
	copyOf := make(map[string]string, len(members))
	for _, m := range members {
		copyOf[m.memberID] = m.copyID
	}
	kept := pass[:0:0]
	for _, id := range pass {
		if live[copyOf[id]] {
			kept = append(kept, id)
			continue
		}
		verdicts[id] = workset.MemberVerdict{Verdict: workset.VerdictDefer, ReasonCode: ReasonIgnored}
	}
	return kept, nil
}

// excludeMembers saves the exclusion of the members in the step's draft under
// the operation version. Only member records change; the common section is
// the common settings' to write (ADR 0008).
func (s *Service) excludeMembers(ctx context.Context, ws string, st step, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if st.exclude == nil {
		return fmt.Errorf("step %s cannot exclude members", st.kind)
	}
	draft, err := s.worksets.GetDraft(ctx, ws, st.kind)
	if err != nil {
		return err
	}
	doc, err := st.exclude(draft.Document, ids)
	if err != nil {
		return err
	}
	_, err = s.worksets.SaveDraft(
		ctx, ws, st.kind, workset.SaveDraftRequest{Document: doc, IfMatchVersion: draft.Version},
	)
	return err
}

// awaitCovers waits until every cover delivery the run's earlier executions
// queued has ended, however it ended: a failed cover does not hold the step
// back, but a pending one would make the execution's admission refuse.
func (s *Service) awaitCovers(ctx context.Context, r *activeRun, st step) error {
	if len(r.executions) == 0 {
		return nil
	}
	return s.until(ctx, func() (bool, error) {
		pending, all := 0, 0
		for _, id := range r.executions {
			report, err := s.store.CoverReport(ctx, id)
			if err != nil {
				return false, err
			}
			pending += report.Counts["pending"] + report.Counts["running"]
			all += len(report.Items)
		}
		if pending == 0 {
			return true, nil
		}
		r.progress(s, st.kind, PhaseWaitingCovers, all-pending, all)
		return false, nil
	})
}

// awaitPlan waits for the planning session and returns the revision it
// published. A canceled or interrupted session stops the run; a failed one
// fails it.
func (s *Service) awaitPlan(
	ctx context.Context, r *activeRun, st step, gen *workset.StartGenerationResult, total int,
) (string, error) {
	if gen.Generation == nil {
		return gen.Revision.PlanID, nil // an unchanged plan answered the request
	}
	ws, id := r.sum.WorksetID, gen.Generation.GenerationID
	var planID string
	err := s.until(ctx, func() (bool, error) {
		g, err := s.worksets.GetGeneration(ctx, ws, st.kind, id)
		if err != nil {
			return false, err
		}
		switch g.Status {
		case workset.GenStatusCompleted:
			planID = g.RevisionID
			return true, nil
		case workset.GenStatusFailed:
			return false, stop(ResultFailed, orCode(g.ErrorCode, "GENERATION_FAILED"))
		case workset.GenStatusCanceled, workset.GenStatusInterrupted:
			return false, stop(ResultStopped, "GENERATION_"+upper(g.Status))
		}
		r.progress(s, st.kind, PhasePlanning, g.CompletedRoots, max(g.TotalRoots, total))
		return false, nil
	})
	return planID, err
}

// awaitExecution waits until the session is terminal; the execution verdicts
// then judge whatever each member's results say, including a session that
// failed, was canceled or was interrupted.
func (s *Service) awaitExecution(ctx context.Context, r *activeRun, st step, id string, total int) error {
	return s.until(ctx, func() (bool, error) {
		e, err := s.worksets.GetExecution(ctx, r.sum.WorksetID, st.kind, id, workset.ExecutionRead{})
		if err != nil {
			return false, err
		}
		switch e.Status {
		case workset.ExecStatusQueued, workset.ExecStatusRunning:
			r.progress(s, st.kind, PhaseExecuting, e.CompletedComponents, max(e.TotalComponents, total))
			return false, nil
		}
		return true, nil
	})
}

// until polls check on the service's interval until it reports done or fails,
// or ctx ends. The Workset's own session tables are the source of truth, so
// nothing is subscribed to and a missed change costs one interval.
func (s *Service) until(ctx context.Context, check func() (bool, error)) error {
	t := time.NewTicker(s.poll)
	defer t.Stop()
	for {
		if done, err := check(); done || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// progress records the running step and its counts when they changed.
func (r *activeRun) progress(s *Service, step, phase string, done, total int) {
	if r.sum.Step == step && r.sum.Phase == phase && r.sum.Done == done && r.sum.Total == total {
		return
	}
	r.sum.Step, r.sum.Phase, r.sum.Done, r.sum.Total = step, phase, done, total
	s.save(r.sum)
}

func orCode(code, fallback string) string {
	if code == "" {
		return fallback
	}
	return code
}
