package conversion_test

import (
	"encoding/json"
	"testing"

	"github.com/Clementine33/preen/backend/internal/conversion"
	"github.com/Clementine33/preen/backend/internal/workset"
)

func TestUnattendedVerdictAlwaysAttention(t *testing.T) {
	task := &conversion.Task{}
	for _, planned := range []string{`{"status":"ok"}`, `{"status":"blocked","reason_code":"SOURCE_AMBIGUOUS"}`} {
		got, err := task.PlanVerdict(json.RawMessage(planned))
		if err != nil || got.Verdict != workset.VerdictAttention || got.ReasonCode == "" {
			t.Fatalf("plan %s = %+v err=%v", planned, got, err)
		}
		for _, status := range []string{workset.ExecComponentSucceeded, workset.ExecComponentFailed} {
			got, err = task.ExecutionVerdict(
				t.Context(),
				json.RawMessage(planned),
				workset.ExecutionComponentView{Status: status},
			)
			if err != nil || got.Verdict != workset.VerdictAttention {
				t.Fatalf("execution %s %s = %+v err=%v", planned, status, got, err)
			}
		}
	}
}
