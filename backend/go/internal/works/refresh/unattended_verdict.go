package refresh

import (
	"context"
	"encoding/json"

	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/workset"
)

var _ workset.UnattendedVerdictTask = (*Task)(nil)

// reasonCoreMissing is recorded when the catalog still has no core for a
// member's work after its refresh ran.
const reasonCoreMissing = "CORE_MISSING"

// planSkipVerdicts classifies every skip reason planning emits. A reason
// missing here is judged attention and fails TestPlanReasonsClassified.
var planSkipVerdicts = map[string]workset.Verdict{
	"NO_WORK_BINDING":     workset.VerdictDefer,
	"SOURCE_MISSING":      workset.VerdictDefer,
	reasonAlreadyComplete: workset.VerdictPass,
}

// PlanVerdict passes refresh, cover and skip ALREADY_COMPLETE, which proceed
// to execution, and defers the skips whose condition is not met yet.
func (*Task) PlanVerdict(planned json.RawMessage) (workset.MemberVerdict, error) {
	var o Outcome
	if err := json.Unmarshal(planned, &o); err != nil {
		return workset.MemberVerdict{}, err
	}
	if o.Action != "skip" {
		return workset.MemberVerdict{Verdict: workset.VerdictPass}, nil
	}
	v, ok := planSkipVerdicts[o.ReasonCode]
	if !ok {
		v = workset.VerdictAttention
	}
	if v == workset.VerdictPass {
		return workset.MemberVerdict{Verdict: v}, nil
	}
	return workset.MemberVerdict{Verdict: v, ReasonCode: o.ReasonCode}, nil
}

// ExecutionVerdict judges by the catalog: pass iff the work now has core data,
// however it got there (imported now, already present, or kept by source
// priority). Whatever error the member's own result carries, such as
// COVER_QUEUE_FAILED, does not change that. A failed result without a task
// result belongs to a member the aborted batch never reached: defer.
func (t *Task) ExecutionVerdict(
	ctx context.Context, planned json.RawMessage, result workset.ExecutionComponentView,
) (workset.MemberVerdict, error) {
	v, err := t.PlanVerdict(planned)
	if err != nil || v.Verdict != workset.VerdictPass {
		return v, err
	}
	if len(result.TaskResult) == 0 {
		return workset.MemberVerdict{Verdict: workset.VerdictDefer, ReasonCode: workset.VerdictReasonNotRun}, nil
	}
	var o Outcome
	if err = json.Unmarshal(planned, &o); err != nil {
		return v, err
	}
	code := works.WorkCode(o.Target.WorkCode)
	states, err := t.catalog.MetadataStates(ctx, []works.WorkCode{code})
	if err != nil {
		return v, err
	}
	if _, ok := states[code][works.GroupCore]; ok {
		return v, nil
	}
	reason := result.ErrorCode
	if reason == "" {
		reason = reasonCoreMissing
	}
	return workset.MemberVerdict{Verdict: workset.VerdictAttention, ReasonCode: reason}, nil
}
