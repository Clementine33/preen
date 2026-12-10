package refresh_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/coverdelivery"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
	"github.com/Clementine33/preen/backend/internal/workset"
)

// coreCatalog holds core for the codes in hasCore only.
type coreCatalog struct{ hasCore map[string]bool }

func (coreCatalog) CoverTargets(context.Context, string, []string) (map[string]coverdelivery.Target, error) {
	return nil, nil
}

func (c coreCatalog) MetadataStates(
	_ context.Context, ids []works.WorkCode,
) (map[works.WorkCode]map[works.DataGroup]works.SourceState, error) {
	out := map[works.WorkCode]map[works.DataGroup]works.SourceState{}
	for _, id := range ids {
		out[id] = make(map[works.DataGroup]works.SourceState)
		if c.hasCore[string(id)] {
			out[id][works.GroupCore] = works.SourceState{}
		} else {
			out[id][works.GroupStatistics] = works.SourceState{}
		}
	}
	return out, nil
}

func TestUnattendedPlanVerdict(t *testing.T) {
	for _, tc := range []struct {
		name, planned string
		want          workset.MemberVerdict
	}{
		{"refresh", `{"action":"refresh"}`, workset.MemberVerdict{Verdict: workset.VerdictPass}},
		{"cover", `{"action":"cover","reason_code":"ALREADY_COMPLETE"}`, workset.MemberVerdict{Verdict: workset.VerdictPass}},
		{"skip ALREADY_COMPLETE", `{"action":"skip","reason_code":"ALREADY_COMPLETE"}`, workset.MemberVerdict{Verdict: workset.VerdictPass}},
		{
			"skip NO_WORK_BINDING", `{"action":"skip","reason_code":"NO_WORK_BINDING"}`,
			workset.MemberVerdict{Verdict: workset.VerdictDefer, ReasonCode: "NO_WORK_BINDING"},
		},
		{
			"skip SOURCE_MISSING", `{"action":"skip","reason_code":"SOURCE_MISSING"}`,
			workset.MemberVerdict{Verdict: workset.VerdictDefer, ReasonCode: "SOURCE_MISSING"},
		},
		{
			"skip unknown reason", `{"action":"skip","reason_code":"NEW_REASON"}`,
			workset.MemberVerdict{Verdict: workset.VerdictAttention, ReasonCode: "NEW_REASON"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := refresh.NewTask(coreCatalog{}, nil).PlanVerdict(json.RawMessage(tc.planned))
			if err != nil || got != tc.want {
				t.Fatalf("got %+v err=%v, want %+v", got, err, tc.want)
			}
		})
	}
}

func TestUnattendedExecutionVerdict(t *testing.T) {
	const refreshed = `{"action":"refresh","target":{"rj":"RJ1"}}`
	withResult := json.RawMessage(`{"rj":"RJ1"}`)
	for _, tc := range []struct {
		name    string
		planned string
		hasCore bool
		result  workset.ExecutionComponentView
		want    workset.MemberVerdict
	}{
		{
			"imported, ignored by priority or already present: core exists", refreshed, true,
			workset.ExecutionComponentView{Status: workset.ExecComponentSucceeded, TaskResult: withResult},
			workset.MemberVerdict{Verdict: workset.VerdictPass},
		},
		{
			"no core after a clean run", refreshed, false,
			workset.ExecutionComponentView{Status: workset.ExecComponentSucceeded, TaskResult: withResult},
			workset.MemberVerdict{Verdict: workset.VerdictAttention, ReasonCode: "CORE_MISSING"},
		},
		{
			"METADATA_UNAVAILABLE without core", refreshed, false,
			workset.ExecutionComponentView{
				Status: workset.ExecComponentFailed, ErrorCode: "METADATA_UNAVAILABLE", TaskResult: withResult,
			},
			workset.MemberVerdict{Verdict: workset.VerdictAttention, ReasonCode: "METADATA_UNAVAILABLE"},
		},
		{
			"METADATA_UNAVAILABLE for other groups, core exists", refreshed, true,
			workset.ExecutionComponentView{
				Status: workset.ExecComponentFailed, ErrorCode: "METADATA_UNAVAILABLE", TaskResult: withResult,
			},
			workset.MemberVerdict{Verdict: workset.VerdictPass},
		},
		{
			"COVER_QUEUE_FAILED culprit with core", refreshed, true,
			workset.ExecutionComponentView{
				Status: workset.ExecComponentFailed, ErrorCode: "COVER_QUEUE_FAILED", TaskResult: withResult,
			},
			workset.MemberVerdict{Verdict: workset.VerdictPass},
		},
		{
			"COVER_QUEUE_FAILED culprit without core", refreshed, false,
			workset.ExecutionComponentView{
				Status: workset.ExecComponentFailed, ErrorCode: "COVER_QUEUE_FAILED", TaskResult: withResult,
			},
			workset.MemberVerdict{Verdict: workset.VerdictAttention, ReasonCode: "COVER_QUEUE_FAILED"},
		},
		{
			"left unprocessed by the aborted batch", refreshed, true,
			workset.ExecutionComponentView{
				Status: workset.ExecComponentFailed, ErrorCode: "COVER_QUEUE_FAILED", ErrorMessage: "queue",
			},
			workset.MemberVerdict{Verdict: workset.VerdictDefer, ReasonCode: workset.VerdictReasonNotRun},
		},
		{
			"cover action", `{"action":"cover","reason_code":"ALREADY_COMPLETE","target":{"rj":"RJ1"}}`, true,
			workset.ExecutionComponentView{Status: workset.ExecComponentSucceeded, TaskResult: withResult},
			workset.MemberVerdict{Verdict: workset.VerdictPass},
		},
		{
			"skip NO_WORK_BINDING stays deferred", `{"action":"skip","reason_code":"NO_WORK_BINDING"}`, true,
			workset.ExecutionComponentView{Status: workset.ExecComponentSucceeded, TaskResult: withResult},
			workset.MemberVerdict{Verdict: workset.VerdictDefer, ReasonCode: "NO_WORK_BINDING"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := refresh.NewTask(coreCatalog{hasCore: map[string]bool{"RJ1": tc.hasCore}}, nil)
			got, err := task.ExecutionVerdict(t.Context(), json.RawMessage(tc.planned), tc.result)
			if err != nil || got != tc.want {
				t.Fatalf("got %+v err=%v, want %+v", got, err, tc.want)
			}
		})
	}
}
