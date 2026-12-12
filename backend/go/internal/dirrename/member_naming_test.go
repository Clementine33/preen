package dirrename_test

import (
	"context"
	"encoding/json"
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
// so it is refused rather than run without it.
func TestPlanWithLegacyCustomNameIsRefused(t *testing.T) {
	_, task, m := fixture(t, "title")
	_, d := planWith(t, task, m, "[{rj}] {title}")
	var o map[string]any
	if err := json.Unmarshal([]byte(d.Components[0].OutcomeJSON), &o); err != nil {
		t.Fatal(err)
	}
	o["custom_name"], o["rebind_to"] = "[RJ00000002] other", "RJ00000002"
	raw, _ := json.Marshal(o)
	d.Components[0].OutcomeJSON = string(raw)
	if _, _, err := task.FreezeExecution(t.Context(), workset.RevisionFacts{Detail: d}); err == nil {
		t.Fatal("legacy custom-name plan frozen for execution")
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

func TestHandRenamedFolderIsFollowedWithoutRescan(t *testing.T) {
	repo, task, m := fixture(t, "title")
	root := detailRoot(m)
	hand := filepath.Join(root, "RJ000001 by hand")
	if err := os.Rename(m.FolderPath, hand); err != nil {
		t.Fatal(err)
	}
	o, d := planWith(t, task, m, "[{rj}] {title}")
	if o.ObservedName != "RJ000001 by hand" || o.Action != "rename" || o.TargetName != "[RJ00000001] title" {
		t.Fatalf("follow: %+v", o)
	}
	facts := runUnit(t, task, m, d)
	if !facts.Renamed {
		t.Fatalf("result: %+v", facts)
	}
	if _, err := os.Stat(filepath.FromSlash(facts.TargetPath)); err != nil {
		t.Fatal(err)
	}
	works, err := repo.RenameWorks(t.Context(), root, []string{facts.TargetPath})
	if err != nil || works[facts.TargetPath].Code != "RJ00000001" {
		t.Fatalf("copy did not follow: %+v %v", works, err)
	}
}

func TestHandRenameToTheTargetNameOnlyRewritesRecords(t *testing.T) {
	repo, task, m := fixture(t, "title")
	root := detailRoot(m)
	target := filepath.Join(root, "[RJ00000001] title")
	if err := os.Rename(m.FolderPath, target); err != nil {
		t.Fatal(err)
	}
	o, d := planWith(t, task, m, "[{rj}] {title}")
	if o.Action != "noop" || o.ObservedName != "[RJ00000001] title" {
		t.Fatalf("follow noop: %+v", o)
	}
	facts := runUnit(t, task, m, d)
	if facts.Renamed {
		t.Fatalf("a record-only follow must not report a disk rename: %+v", facts)
	}
	works, err := repo.RenameWorks(t.Context(), root, []string{filepath.ToSlash(target)})
	if err != nil || works[filepath.ToSlash(target)].Code != "RJ00000001" {
		t.Fatalf("records not rewritten: %+v %v", works, err)
	}
}

func TestAmbiguousHandRenameStaysMissing(t *testing.T) {
	_, task, m := fixture(t, "title")
	root := detailRoot(m)
	if err := os.Rename(m.FolderPath, filepath.Join(root, "RJ000001 first")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "RJ000001 second"), 0o755); err != nil {
		t.Fatal(err)
	}
	o, _ := planWith(t, task, m, "[{rj}] {title}")
	if o.ObservedName != "" || o.ReasonCode != "SOURCE_MISSING" {
		t.Fatalf("ambiguous follow: %+v", o)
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

// A crash after the disk rename of a followed folder leaves the records at the
// recorded path; repair has to move them from there.
func TestStartupRepairMovesRecordsOfAFollowedFolderFromTheirRecordedPath(t *testing.T) {
	f := newRenameRun(t)
	ex := f.start(t)
	var req struct {
		Units []workset.ExecutionUnit `json:"units"`
	}
	if err := json.Unmarshal([]byte(ex.RequestJSON), &req); err != nil {
		t.Fatal(err)
	}
	var o dirrename.Outcome
	if err := json.Unmarshal(req.Units[0].Payload, &o); err != nil {
		t.Fatal(err)
	}
	o.ObservedName = "RJ000001 by hand"
	req.Units[0].Payload, _ = json.Marshal(o)
	raw, _ := json.Marshal(req)
	if _, err := f.repo.DB().
		Exec(`UPDATE plan_execution_requests SET request_json=? WHERE execution_id=?`, string(raw), ex.ExecutionID); err != nil {
		t.Fatal(err)
	}
	// The disk got as far as the final name; the records never left the old path.
	target := filepath.Join(detailRoot(f.member), o.TargetName)
	if err := filesystem.RenameNoReplace(f.member.FolderPath, target); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.InterruptStaleExecutions(); err != nil {
		t.Fatal(err)
	}
	if errs := f.task.RecoverInterrupted(t.Context(), f.repo); len(errs) > 0 {
		t.Fatal(errs)
	}
	rows, err := f.repo.ListExecutionComponentResults(ex.ExecutionID, 0, 0)
	if err != nil || len(rows) != 1 || rows[0].Status != workset.ExecComponentSucceeded {
		t.Fatalf("repair result: %+v %v", rows, err)
	}
	works, err := f.repo.RenameWorks(t.Context(), detailRoot(f.member), []string{filepath.ToSlash(target)})
	if err != nil || works[filepath.ToSlash(target)].Code != "RJ00000001" {
		t.Fatalf("records did not follow the folder: %+v %v", works, err)
	}
}
