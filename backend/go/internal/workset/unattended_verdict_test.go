package workset_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Clementine33/preen/backend/internal/conversion"
	"github.com/Clementine33/preen/backend/internal/workset"
)

// verdictTask stands in for a task: it passes everything that reaches it.
type verdictTask struct {
	workset.Task

	asked int
}

func (v *verdictTask) PlanVerdict(json.RawMessage) (workset.MemberVerdict, error) {
	return workset.MemberVerdict{Verdict: workset.VerdictPass}, nil
}

func (v *verdictTask) ExecutionVerdict(
	context.Context, json.RawMessage, workset.ExecutionComponentView,
) (workset.MemberVerdict, error) {
	v.asked++
	return workset.MemberVerdict{Verdict: workset.VerdictPass}, nil
}

func TestMemberExecutionVerdictGenericRules(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result *workset.ExecutionComponentView
		want   workset.MemberVerdict
		asked  int
	}{
		{"no result row", nil, workset.MemberVerdict{Verdict: workset.VerdictDefer, ReasonCode: "NOT_RUN"}, 0},
		{
			"pending after first-error-stop",
			&workset.ExecutionComponentView{Status: workset.ExecComponentPending},
			workset.MemberVerdict{Verdict: workset.VerdictDefer, ReasonCode: "NOT_RUN"}, 0,
		},
		{
			"canceled or interrupted",
			&workset.ExecutionComponentView{Status: workset.ExecComponentCanceled},
			workset.MemberVerdict{Verdict: workset.VerdictDefer, ReasonCode: "CANCELED"}, 0,
		},
		{
			"succeeded reaches the task",
			&workset.ExecutionComponentView{Status: workset.ExecComponentSucceeded},
			workset.MemberVerdict{Verdict: workset.VerdictPass}, 1,
		},
		{
			"failed reaches the task",
			&workset.ExecutionComponentView{Status: workset.ExecComponentFailed},
			workset.MemberVerdict{Verdict: workset.VerdictPass}, 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := &verdictTask{}
			got, err := workset.MemberExecutionVerdict(
				t.Context(), task, []workset.MemberComponent{{Planned: json.RawMessage(`{}`), Result: tc.result}},
			)
			if err != nil || got != tc.want || task.asked != tc.asked {
				t.Fatalf("got %+v err=%v asked=%d, want %+v asked=%d", got, err, task.asked, tc.want, tc.asked)
			}
		})
	}
}

func TestMemberVerdictFoldsWorstComponent(t *testing.T) {
	// Conversion is always attention; a member with no component passes.
	task := conversion.New(nil, nil, nil, nil, nil, nil)
	got, err := workset.MemberPlanVerdict(task, []json.RawMessage{json.RawMessage(`{}`), json.RawMessage(`{}`)})
	if err != nil || got.Verdict != workset.VerdictAttention || got.ReasonCode == "" {
		t.Fatalf("conversion = %+v err=%v", got, err)
	}
	got, err = workset.MemberPlanVerdict(task, nil)
	if err != nil || got.Verdict != workset.VerdictPass {
		t.Fatalf("no components = %+v err=%v", got, err)
	}
	got, err = workset.MemberExecutionVerdict(t.Context(), task, []workset.MemberComponent{
		{
			Planned: json.RawMessage(`{}`),
			Result:  &workset.ExecutionComponentView{Status: workset.ExecComponentSucceeded},
		},
		{Planned: json.RawMessage(`{}`)},
	})
	if err != nil || got.Verdict != workset.VerdictAttention {
		t.Fatalf("attention outranks defer: %+v err=%v", got, err)
	}
}

func TestMemberVerdictRejectsTaskWithoutCapability(t *testing.T) {
	if _, err := workset.MemberPlanVerdict(plainTask{}, nil); err == nil {
		t.Fatal("task without verdict seam must error")
	}
}

type plainTask struct{ workset.Task }

func (plainTask) Kind() string { return "plain" }
