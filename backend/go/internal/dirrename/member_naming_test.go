package dirrename_test

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/Clementine33/preen/backend/internal/adapters/filesystem"
	"github.com/Clementine33/preen/backend/internal/dirrename"
	"github.com/Clementine33/preen/backend/internal/workset"
)

// planWith plans one member with the given template.
func planWith(t *testing.T, task *dirrename.Task, m *workset.WorksetMember, template string) (
	dirrename.Outcome, *workset.PlanDetail,
) {
	t.Helper()
	raw, _ := json.Marshal(dirrename.Draft{
		SchemaVersion: 1,
		Common:        dirrename.Common{Template: template},
		Members:       []dirrename.Member{},
	})
	plan, err := task.PlanSession(
		t.Context(),
		workset.PlanSessionInput{LibraryRoot: detailRoot(m), RawDraft: raw, Members: []*workset.WorksetMember{m}},
	)
	if err != nil {
		t.Fatal(err)
	}
	var o dirrename.Outcome
	if err := json.Unmarshal(plan.Units[0].Payload, &o); err != nil {
		t.Fatal(err)
	}
	return o, detail(plan)
}

func runUnit(t *testing.T, task *dirrename.Task, m *workset.WorksetMember, d *workset.PlanDetail) dirrename.Result {
	t.Helper()
	frozen, reasons, err := task.FreezeExecution(context.Background(), workset.RevisionFacts{Detail: d})
	if err != nil || len(reasons) > 0 {
		t.Fatalf("freeze: %v %v", reasons, err)
	}
	prepared, err := task.PrepareUnit(
		t.Context(),
		workset.UnitRunInput{WorksetRoot: detailRoot(m), Unit: frozen.Units[0]},
	)
	if err != nil {
		t.Fatal(err)
	}
	res, err := prepared.Commit(t.Context())
	if err != nil || res.ErrorCode != "" {
		t.Fatalf("commit: %+v %v", res, err)
	}
	var facts dirrename.Result
	if err := json.Unmarshal(res.TaskResult, &facts); err != nil {
		t.Fatal(err)
	}
	return facts
}

// Drafts are disposable: a saved per-folder name is dropped, exclusions stay.
func TestLegacyMemberNameIsDropped(t *testing.T) {
	_, task, m := fixture(t, "title")
	normalized, _, _, err := task.NormalizeDraft([]byte(
		`{"schema_version":1,"common":{"template":"[{rj}] {title}"},"members":[`+
			`{"member_id":"`+m.MemberID+`","excluded":true,"name":"x"}]}`,
	), []*workset.WorksetMember{m})
	want := `{"schema_version":1,"common":{"template":"[{rj}] {title}"},"members":[{"member_id":"` + m.MemberID + `","excluded":true}]}`
	if err != nil || string(normalized) != want {
		t.Fatalf("legacy name: %s %v", normalized, err)
	}
}

// A plan frozen with a custom name may need a rebind it can no longer carry,
// and one frozen with a followed hand rename names a folder planning no longer
// reads, so either is refused rather than run without it.
func TestPlanWithLegacyCustomNameIsRefused(t *testing.T) {
	_, task, m := fixture(t, "title")
	_, d := planWith(t, task, m, "[{rj}] {title}")
	var o map[string]any
	if err := json.Unmarshal([]byte(d.Components[0].OutcomeJSON), &o); err != nil {
		t.Fatal(err)
	}
	for field, value := range map[string]string{"custom_name": "[RJ00000002] other", "observed_name": "RJ000001 by hand"} {
		legacy := maps.Clone(o)
		legacy[field] = value
		raw, _ := json.Marshal(legacy)
		d.Components[0].OutcomeJSON = string(raw)
		if _, _, err := task.FreezeExecution(t.Context(), workset.RevisionFacts{Detail: d}); err == nil {
			t.Fatalf("legacy %s plan frozen for execution", field)
		}
	}
}

func TestBlockedFolderIsSkippedAndTheRunGoesOn(t *testing.T) {
	_, task, m := fixture(t, "RJ000002")
	o, d := planWith(t, task, m, "[{rj}] {title}")
	if o.Action != "blocked" {
		t.Fatalf("plan: %+v", o)
	}
	facts := runUnit(t, task, m, d)
	if facts.Renamed || facts.Skipped != "WORK_CODE_AMBIGUOUS" {
		t.Fatalf("result: %+v", facts)
	}
	if _, err := os.Stat(m.FolderPath); err != nil {
		t.Fatal("blocked folder was touched", err)
	}
}

// Batch rename never follows a hand rename: renaming one folder by hand is the
// file tree's job, which moves its records itself. A recorded folder that is gone
// from disk is simply missing.
func TestHandRenamedFolderIsNotFollowed(t *testing.T) {
	_, task, m := fixture(t, "title")
	if err := os.Rename(m.FolderPath, filepath.Join(detailRoot(m), "RJ000001 by hand")); err != nil {
		t.Fatal(err)
	}
	o, _ := planWith(t, task, m, "[{rj}] {title}")
	if o.Action != "blocked" || o.ReasonCode != "SOURCE_MISSING" {
		t.Fatalf("plan: %+v", o)
	}
}

func TestVoiceActorSeparatorJoinsActorsAndIsValidated(t *testing.T) {
	_, _, m := fixture(t, "title")
	catalog := namedCatalog{map[string]dirrename.Work{
		m.FolderPath: {Code: "RJ00000001", Values: map[string]string{"title": "t"}, VoiceActors: []string{"a", "b"}},
	}}
	task := dirrename.New(catalog, filesystem.ReadRenameDirectory)
	for _, tc := range []struct {
		separator string
		want      string
	}{
		{"", "[RJ00000001] a、b"},
		{" & ", "[RJ00000001] a & b"},
	} {
		raw, _ := json.Marshal(dirrename.Draft{
			SchemaVersion: 1,
			Common:        dirrename.Common{Template: "[{rj}] {voice_actors}", VoiceActorSeparator: tc.separator},
			Members:       []dirrename.Member{},
		})
		plan, err := task.PlanSession(
			t.Context(),
			workset.PlanSessionInput{LibraryRoot: detailRoot(m), RawDraft: raw, Members: []*workset.WorksetMember{m}},
		)
		if err != nil {
			t.Fatal(err)
		}
		var o dirrename.Outcome
		if err := json.Unmarshal(plan.Units[0].Payload, &o); err != nil || o.TargetName != tc.want {
			t.Fatalf("separator %q: %+v %v", tc.separator, o, err)
		}
	}
	for _, bad := range []string{"/", `a\b`, "x\ty", "12345678901234567"} {
		raw, _ := json.Marshal(dirrename.Draft{
			SchemaVersion: 1,
			Common:        dirrename.Common{Template: "[{rj}] {voice_actors}", VoiceActorSeparator: bad},
			Members:       []dirrename.Member{},
		})
		if err := task.ValidateDraft(raw, []*workset.WorksetMember{m}); err == nil {
			t.Errorf("accepted separator %q", bad)
		}
	}
}
