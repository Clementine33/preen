package workset

import (
	"context"
	"encoding/json"
	"sort"
)

// PlanVerdicts judges every member that owns a frozen root of the revision, by
// the task's plan-stage verdict over that member's planned components. Payloads
// are handed to the task untouched (ADR 0004); members the plan excluded own no
// root and are absent from the result.
func (s *serviceImpl) PlanVerdicts(
	ctx context.Context, worksetID, operationType, planID string,
) (map[string]MemberVerdict, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	op, err := s.loadOperation(worksetID, operationType)
	if err != nil {
		return nil, err
	}
	task, err := s.requireTask(operationType)
	if err != nil {
		return nil, err
	}
	if _, err = s.repo.GetOperationRevision(op.WorksetID, op.OperationType, planID); err != nil {
		return nil, NewError(ErrKindNotFound, "REVISION_NOT_FOUND", "revision not found", err)
	}
	detail, err := s.repo.GetPlanDetail(planID)
	if err != nil {
		return nil, NewError(ErrKindInternal, "INTERNAL", "failed to load revision plan", err)
	}
	owner := rootOwners(detail.Roots)
	planned := make(map[string][]json.RawMessage, len(detail.Roots))
	for _, id := range owner {
		planned[id] = nil
	}
	sort.SliceStable(detail.Components, func(i, j int) bool {
		return detail.Components[i].ComponentIndex < detail.Components[j].ComponentIndex
	})
	for _, c := range detail.Components {
		if id := owner[c.RootIndex]; id != "" {
			planned[id] = append(planned[id], json.RawMessage(c.OutcomeJSON))
		}
	}
	out := make(map[string]MemberVerdict, len(planned))
	for id, raws := range planned {
		if out[id], err = MemberPlanVerdict(task, raws); err != nil {
			return nil, NewError(ErrKindInternal, "VERDICT_FAILED", "failed to judge a planned member", err)
		}
	}
	return out, nil
}

// ExecutionVerdicts judges every member the session ran: its frozen units
// paired with their stored results. A unit with no result row never ran.
func (s *serviceImpl) ExecutionVerdicts(
	ctx context.Context, worksetID, operationType, executionID string,
) (map[string]MemberVerdict, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	e, err := s.loadExecution(worksetID, operationType, executionID)
	if err != nil {
		return nil, err
	}
	task, err := s.requireTask(operationType)
	if err != nil {
		return nil, err
	}
	req, err := parseExecutionRequest(e.RequestJSON)
	if err != nil {
		return nil, NewError(ErrKindInternal, "REQUEST_LOAD_FAILED", "failed to load the frozen request", err)
	}
	frame, err := s.repo.GetPlanFrame(e.PlanID)
	if err != nil {
		return nil, NewError(ErrKindInternal, "INTERNAL", "failed to load plan roots", err)
	}
	results, err := s.repo.ListExecutionComponentResults(e.ExecutionID, 0, 0)
	if err != nil {
		return nil, NewError(ErrKindInternal, "INTERNAL", "failed to load component results", err)
	}
	stored := make(map[int]ExecutionComponentResult, len(results))
	for _, r := range results {
		stored[r.ComponentIndex] = r
	}
	owner := rootOwners(frame.Roots)
	byMember := make(map[string][]MemberComponent)
	for _, u := range req.Units {
		id := owner[u.RootIndex]
		if id == "" {
			continue
		}
		c := MemberComponent{Planned: u.Payload}
		if res, ok := stored[u.Index]; ok {
			view := ExecutionComponentView{ComponentIndex: u.Index, ComponentID: u.ID, RootPath: u.RootPath}
			applyComponentResult(&view, res)
			c.Result = &view
		}
		byMember[id] = append(byMember[id], c)
	}
	out := make(map[string]MemberVerdict, len(byMember))
	for id, comps := range byMember {
		if out[id], err = MemberExecutionVerdict(ctx, task, comps); err != nil {
			return nil, NewError(ErrKindInternal, "VERDICT_FAILED", "failed to judge an executed member", err)
		}
	}
	return out, nil
}

// rootOwners maps a frozen root index to the member that owns it.
func rootOwners(roots []PlanRootRecord) map[int]string {
	out := make(map[int]string, len(roots))
	for _, r := range roots {
		if r.MemberID != "" {
			out[r.RootIndex] = r.MemberID
		}
	}
	return out
}
