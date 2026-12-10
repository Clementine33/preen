package dirrename

import (
	"context"
	"encoding/json"

	"github.com/Clementine33/preen/backend/internal/workset"
)

var _ workset.UnattendedVerdictTask = (*Task)(nil)

// planBlockVerdicts classifies every block reason planning emits: the
// conditions that may clear by the next intake defer, the rest need the user.
// A reason missing here is judged attention and fails TestPlanReasonsClassified.
var planBlockVerdicts = map[string]workset.Verdict{
	"WORK_UNBOUND":         workset.VerdictDefer,
	"SOURCE_MISSING":       workset.VerdictDefer,
	"SOURCE_NOT_DIRECTORY": workset.VerdictDefer,
	"METADATA_MISSING":     workset.VerdictAttention,
	"NAME_TOO_LONG":        workset.VerdictAttention,
	"NAME_RESERVED":        workset.VerdictAttention,
	"NAME_CODE_INVALID":    workset.VerdictAttention,
	"WORK_CODE_AMBIGUOUS":  workset.VerdictAttention,
	"TARGET_EXISTS":        workset.VerdictAttention,
	"TARGET_COLLISION":     workset.VerdictAttention,
	"CASE_ONLY_RENAME":     workset.VerdictAttention,
}

// reasonInputChanged is the execution failure meaning the folder moved under
// the frozen plan; the next intake re-plans it.
const reasonInputChanged = "INPUT_CHANGED"

// PlanVerdict passes rename and noop (including observed_name follow) and
// judges a blocked component by its reason code.
func (*Task) PlanVerdict(planned json.RawMessage) (workset.MemberVerdict, error) {
	var o Outcome
	if err := json.Unmarshal(planned, &o); err != nil {
		return workset.MemberVerdict{}, err
	}
	if o.Action != "blocked" {
		return workset.MemberVerdict{Verdict: workset.VerdictPass}, nil
	}
	v, ok := planBlockVerdicts[o.ReasonCode]
	if !ok {
		v = workset.VerdictAttention
	}
	return workset.MemberVerdict{Verdict: v, ReasonCode: o.ReasonCode}, nil
}

// ExecutionVerdict keeps a blocked component's plan verdict (execution skips
// it), defers INPUT_CHANGED and sends every other failure to the user.
func (t *Task) ExecutionVerdict(
	_ context.Context, planned json.RawMessage, result workset.ExecutionComponentView,
) (workset.MemberVerdict, error) {
	v, err := t.PlanVerdict(planned)
	if err != nil || v.Verdict != workset.VerdictPass {
		return v, err
	}
	switch {
	case result.Status != workset.ExecComponentFailed:
		return v, nil
	case result.ErrorCode == reasonInputChanged:
		return workset.MemberVerdict{Verdict: workset.VerdictDefer, ReasonCode: reasonInputChanged}, nil
	}
	return workset.MemberVerdict{Verdict: workset.VerdictAttention, ReasonCode: result.ErrorCode}, nil
}
