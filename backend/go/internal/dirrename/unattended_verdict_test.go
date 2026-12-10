package dirrename_test

import (
	"testing"

	"github.com/Clementine33/preen/backend/internal/dirrename"
	"github.com/Clementine33/preen/backend/internal/workset"
)

func TestUnattendedVerdict(t *testing.T) {
	const (
		pass, attn, deferred = workset.VerdictPass, workset.VerdictAttention, workset.VerdictDefer
		ok, failed           = workset.ExecComponentSucceeded, workset.ExecComponentFailed
	)
	blocked := func(code string) string { return `{"action":"blocked","reason_code":"` + code + `"}` }
	for _, tc := range []struct {
		name    string
		planned string
		status  string // empty: plan stage only
		code    string // execution error code
		want    workset.Verdict
		reason  string
	}{
		{"rename", `{"action":"rename"}`, "", "", pass, ""},
		{"noop", `{"action":"noop"}`, "", "", pass, ""},
		{"noop observed_name follow", `{"action":"noop","observed_name":"hand"}`, "", "", pass, ""},
		{"WORK_UNBOUND", blocked("WORK_UNBOUND"), "", "", deferred, "WORK_UNBOUND"},
		{"SOURCE_MISSING", blocked("SOURCE_MISSING"), "", "", deferred, "SOURCE_MISSING"},
		{"SOURCE_NOT_DIRECTORY", blocked("SOURCE_NOT_DIRECTORY"), "", "", deferred, "SOURCE_NOT_DIRECTORY"},
		{"METADATA_MISSING", blocked("METADATA_MISSING"), "", "", attn, "METADATA_MISSING"},
		{"NAME_TOO_LONG", blocked("NAME_TOO_LONG"), "", "", attn, "NAME_TOO_LONG"},
		{"NAME_RESERVED", blocked("NAME_RESERVED"), "", "", attn, "NAME_RESERVED"},
		{"NAME_CODE_INVALID", blocked("NAME_CODE_INVALID"), "", "", attn, "NAME_CODE_INVALID"},
		{"WORK_CODE_AMBIGUOUS", blocked("WORK_CODE_AMBIGUOUS"), "", "", attn, "WORK_CODE_AMBIGUOUS"},
		{"TARGET_EXISTS", blocked("TARGET_EXISTS"), "", "", attn, "TARGET_EXISTS"},
		{"TARGET_COLLISION", blocked("TARGET_COLLISION"), "", "", attn, "TARGET_COLLISION"},
		{"CASE_ONLY_RENAME", blocked("CASE_ONLY_RENAME"), "", "", attn, "CASE_ONLY_RENAME"},
		{"unknown block reason", blocked("NEW_REASON"), "", "", attn, "NEW_REASON"},
		{"executed rename", `{"action":"rename"}`, ok, "", pass, ""},
		{"executed noop", `{"action":"noop"}`, ok, "", pass, ""},
		{"INPUT_CHANGED", `{"action":"rename"}`, failed, "INPUT_CHANGED", deferred, "INPUT_CHANGED"},
		{"COMPONENT_RENAME_FAILED", `{"action":"rename"}`, failed, "COMPONENT_RENAME_FAILED", attn, "COMPONENT_RENAME_FAILED"},
		{"RENAME_STATE_SYNC_FAILED", `{"action":"rename"}`, failed, "RENAME_STATE_SYNC_FAILED", attn, "RENAME_STATE_SYNC_FAILED"},
		{"RENAME_ROLLBACK_FAILED", `{"action":"rename"}`, failed, "RENAME_ROLLBACK_FAILED", attn, "RENAME_ROLLBACK_FAILED"},
		{"COMPONENT_NAME_TOO_LONG", `{"action":"rename"}`, failed, "COMPONENT_NAME_TOO_LONG", attn, "COMPONENT_NAME_TOO_LONG"},
		{"blocked keeps plan verdict after execution", blocked("WORK_UNBOUND"), ok, "", deferred, "WORK_UNBOUND"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := &dirrename.Task{}
			var got workset.MemberVerdict
			var err error
			if tc.status == "" {
				got, err = task.PlanVerdict([]byte(tc.planned))
			} else {
				got, err = task.ExecutionVerdict(
					t.Context(),
					[]byte(tc.planned),
					workset.ExecutionComponentView{Status: tc.status, ErrorCode: tc.code},
				)
			}
			if err != nil || got.Verdict != tc.want || got.ReasonCode != tc.reason {
				t.Fatalf("got %+v err=%v, want %s/%s", got, err, tc.want, tc.reason)
			}
		})
	}
}
