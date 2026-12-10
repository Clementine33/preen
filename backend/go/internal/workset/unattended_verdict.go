package workset

import (
	"context"
	"encoding/json"
)

// Verdict is the Unattended Verdict of one member at one step (CONTEXT.md,
// ADR 0021 decision 2): continue, ask the user, or retry on the next intake.
type Verdict string

const (
	VerdictPass      Verdict = "pass"
	VerdictAttention Verdict = "attention"
	VerdictDefer     Verdict = "defer"
)

// Step-level reason codes the generic rule records when a member never ran.
const (
	VerdictReasonCanceled = "CANCELED"
	VerdictReasonNotRun   = "NOT_RUN"
)

// MemberVerdict is a verdict with the step-level reason code to record; the
// code is empty for pass.
type MemberVerdict struct {
	Verdict    Verdict
	ReasonCode string
}

// UnattendedVerdictTask judges one frozen component without an operator. The
// orchestrator reads only MemberVerdict and never decodes a task payload
// (ADR 0004). Members the session canceled or never ran are judged generically
// by MemberExecutionVerdict before the task is asked.
type UnattendedVerdictTask interface {
	// PlanVerdict judges one planned component: pass means it proceeds to
	// execution.
	PlanVerdict(planned json.RawMessage) (MemberVerdict, error)
	// ExecutionVerdict judges one component after its execution result
	// landed with status succeeded or failed.
	ExecutionVerdict(ctx context.Context, planned json.RawMessage, result ExecutionComponentView) (MemberVerdict, error)
}

// MemberComponent is one frozen component of a member with its execution
// result; Result is nil when the component has no result row.
type MemberComponent struct {
	Planned json.RawMessage
	Result  *ExecutionComponentView
}

// MemberPlanVerdict folds the plan-stage verdicts of one member's planned
// components. A member without components has nothing to do and passes.
func MemberPlanVerdict(task Task, planned []json.RawMessage) (MemberVerdict, error) {
	t, err := verdictTask(task)
	if err != nil {
		return MemberVerdict{}, err
	}
	out := MemberVerdict{Verdict: VerdictPass}
	for _, raw := range planned {
		v, err := t.PlanVerdict(raw)
		if err != nil {
			return MemberVerdict{}, err
		}
		out = worseVerdict(out, v)
	}
	return out, nil
}

// MemberExecutionVerdict folds the post-execution verdicts of one member's
// components. A component the session canceled, interrupted or never ran —
// including those a first-error-stop left pending — defers before the task is
// asked. Members of several components take the worst verdict:
// attention over defer over pass.
func MemberExecutionVerdict(ctx context.Context, task Task, components []MemberComponent) (MemberVerdict, error) {
	t, err := verdictTask(task)
	if err != nil {
		return MemberVerdict{}, err
	}
	out := MemberVerdict{Verdict: VerdictPass}
	for _, c := range components {
		var v MemberVerdict
		switch {
		case c.Result == nil || c.Result.Status == ExecComponentPending:
			v = MemberVerdict{VerdictDefer, VerdictReasonNotRun}
		case c.Result.Status == ExecComponentCanceled:
			v = MemberVerdict{VerdictDefer, VerdictReasonCanceled}
		default:
			if v, err = t.ExecutionVerdict(ctx, c.Planned, *c.Result); err != nil {
				return MemberVerdict{}, err
			}
		}
		out = worseVerdict(out, v)
	}
	return out, nil
}

func verdictTask(task Task) (UnattendedVerdictTask, error) {
	t, ok := task.(UnattendedVerdictTask)
	if !ok {
		return nil, NewError(ErrKindInternal, "VERDICT_UNSUPPORTED",
			"task "+task.Kind()+" declares no unattended verdict", nil)
	}
	return t, nil
}

// worseVerdict keeps the more severe of two verdicts (attention, defer, pass),
// the earlier one on a tie so its reason code stands.
func worseVerdict(a, b MemberVerdict) MemberVerdict {
	rank := map[Verdict]int{VerdictPass: 0, VerdictDefer: 1, VerdictAttention: 2}
	if rank[b.Verdict] > rank[a.Verdict] {
		return b
	}
	return a
}
