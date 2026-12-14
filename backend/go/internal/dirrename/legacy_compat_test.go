package dirrename_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/Clementine33/preen/backend/internal/adapters/httpapi"
	"github.com/Clementine33/preen/backend/internal/dirrename"
	"github.com/Clementine33/preen/backend/internal/testutil/wirecheck"
	"github.com/Clementine33/preen/backend/internal/workset"
)

func TestLegacyDraftProjectionAndMemberSaveOverHTTP(t *testing.T) {
	repo, task, _ := fixture(t, "Title 【特典】 Vol.2")
	svc := workset.NewService(repo, 1, 1, []workset.Task{task}, nil, nil)
	libs, err := repo.ListLibraries()
	if err != nil {
		t.Fatal(err)
	}
	created, err := svc.CreateCurrentWorkset(t.Context(), workset.CreateCurrentRequest{
		LibraryID:     libs[0].ID,
		OperationType: "rename",
		Selection:     workset.Selection{All: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	id := created.Workset.WorksetID
	members, err := repo.ListWorksetMembers(id)
	if err != nil || len(members) == 0 {
		t.Fatalf("ListWorksetMembers: %+v err=%v", members, err)
	}
	legacyDraft := `{"schema_version":1,"common":{"template":"[{rj}] {title}","strip_bracketed_title":true,"strip_tilde_title":true,"strip_book_title":true},"members":[{"member_id":"` + members[0].MemberID + `","excluded":false,"name":"ignored"}]}`
	if _, execErr := repo.DB().Exec(
		`UPDATE workset_operation_drafts SET draft_json = ? WHERE workset_id = ? AND operation_type = 'rename'`,
		legacyDraft, id,
	); execErr != nil {
		t.Fatal(execErr)
	}

	handler := wirecheck.Handler(t, httpapi.NewServer(httpapi.Dependencies{Token: "test-token", WorksetService: svc}))
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/worksets/"+id+"/operations/rename/draft", nil)
	getReq.Header.Set("Authorization", "Bearer test-token")
	getResp := httptest.NewRecorder()
	handler.ServeHTTP(getResp, getReq)
	if getResp.Code != http.StatusOK {
		t.Fatalf("GET legacy draft: %d %s", getResp.Code, getResp.Body.String())
	}

	var got struct {
		Version int `json:"version"`
		Task    struct {
			Payload dirrename.Draft `json:"payload"`
		} `json:"task"`
	}
	if err = json.Unmarshal(getResp.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	wantFilters := []dirrename.TitleFilter{
		{Start: "【", End: "】"},
		{Start: "～", End: "～"},
		{Start: "~", End: "~"},
		{Start: "《", End: "》"},
	}
	if !slices.Equal(got.Task.Payload.Common.TitleFilters, wantFilters) {
		t.Fatalf("projected filters = %+v, want %+v", got.Task.Payload.Common.TitleFilters, wantFilters)
	}

	// Read projection must not mutate the persisted draft or version.
	stored, err := repo.GetOperationDraft(id, "rename")
	if err != nil || stored.DraftJSON != legacyDraft {
		t.Fatalf("GET mutated stored draft: %+v err=%v", stored, err)
	}

	// Member-only PUT using the projected document must pass COMMON_SETTINGS_MISMATCH.
	got.Task.Payload.Members = []dirrename.Member{{MemberID: members[0].MemberID, Excluded: true}}
	body, _ := json.Marshal(got.Task.Payload)
	putReq := httptest.NewRequest(
		http.MethodPut,
		"/api/v1/worksets/"+id+"/operations/rename/draft",
		bytes.NewReader(body),
	)
	putReq.Header.Set("Authorization", "Bearer test-token")
	putReq.Header.Set("If-Match", "1")
	putResp := httptest.NewRecorder()
	handler.ServeHTTP(putResp, putReq)
	if putResp.Code != http.StatusOK {
		t.Fatalf("member-only PUT after legacy GET failed: %d %s", putResp.Code, putResp.Body.String())
	}
}

func TestLegacyCommonSettingsETagWritebackAndCorruptSeedRefusal(t *testing.T) {
	repo, task, _ := fixture(t, "Title")
	svc := workset.NewService(repo, 1, 1, []workset.Task{task}, nil, nil)
	libs, err := repo.ListLibraries()
	if err != nil {
		t.Fatal(err)
	}
	if _, execErr := repo.DB().Exec(
		`INSERT INTO common_settings (operation_type, settings_json, updated_at) VALUES ('rename', ?, '2026-01-01T00:00:00Z')`,
		`{"template":"[{rj}] {title}","strip_bracketed_title":true}`,
	); execErr != nil {
		t.Fatal(execErr)
	}

	handler := wirecheck.Handler(t, httpapi.NewServer(httpapi.Dependencies{Token: "test-token", WorksetService: svc}))
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/rename/settings", nil)
	getReq.Header.Set("Authorization", "Bearer test-token")
	getResp := httptest.NewRecorder()
	handler.ServeHTTP(getResp, getReq)
	if getResp.Code != http.StatusOK {
		t.Fatalf("GET legacy settings: %d %s", getResp.Code, getResp.Body.String())
	}
	etag := getResp.Header().Get("ETag")
	if etag == "" || !bytes.Contains(getResp.Body.Bytes(), []byte(`"start":"【"`)) {
		t.Fatalf("unexpected settings response: etag=%q body=%s", etag, getResp.Body.String())
	}

	putBody := `{"settings":{"template":"[{rj}] {title}","title_filters":[{"start":"《","end":"》"}]}}`
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/tasks/rename/settings", bytes.NewBufferString(putBody))
	putReq.Header.Set("Authorization", "Bearer test-token")
	putReq.Header.Set("If-Match", etag)
	putResp := httptest.NewRecorder()
	handler.ServeHTTP(putResp, putReq)
	if putResp.Code != http.StatusOK || putResp.Header().Get("ETag") == etag {
		t.Fatalf(
			"PUT settings after legacy GET: %d etag=%q body=%s",
			putResp.Code,
			putResp.Header().Get("ETag"),
			putResp.Body.String(),
		)
	}

	// Corrupt stored settings must refuse new worksets rather than silently seeding defaults.
	if _, execErr := repo.DB().Exec(
		`UPDATE common_settings SET settings_json = ? WHERE operation_type = 'rename'`,
		`{"template":"{unknown}"}`,
	); execErr != nil {
		t.Fatal(execErr)
	}
	_, createErr := svc.CreateCurrentWorkset(t.Context(), workset.CreateCurrentRequest{
		LibraryID:     libs[0].ID,
		OperationType: "rename",
		Selection:     workset.Selection{All: true},
	})
	if werr, ok := workset.AsError(createErr); !ok || werr.Code != "COMMON_SETTINGS_UNREADABLE" {
		t.Fatalf("corrupt common_settings gave %v, want COMMON_SETTINGS_UNREADABLE", createErr)
	}
	// Direct SeedDraft still falls back cleanly when called with invalid bytes.
	if seed, _, _ := task.SeedDraft([]byte(`{bad`)); !bytes.Contains(seed, []byte(`"[{rj}] {title}"`)) {
		t.Fatalf("direct SeedDraft fallback = %s", seed)
	}
}

func TestLegacyFrozenRevisionsReviewAndFreshness(t *testing.T) {
	_, task, member := fixture(t, "Title 【特典】 Vol.2")
	legacyPolicy := `{"template":"[{rj}] {title}","strip_bracketed_title":true,"strip_tilde_title":true}`
	legacyDraft := []byte(
		`{"schema_version":1,"common":` + legacyPolicy + `,"members":[{"member_id":"` + member.MemberID + `","excluded":false,"name":"old"}]}`,
	)

	members, err := task.RevisionMembers(workset.RevisionFacts{
		DraftSnapshot: legacyDraft,
		Members:       []*workset.WorksetMember{member},
	})
	if err != nil {
		t.Fatal(err)
	}
	wirecheck.AssertSchema(t, "dirrename_Common", members[0].Payload)

	buildPlan := func(title, target string) *workset.PlanDetail {
		o, _ := json.Marshal(dirrename.Outcome{
			MemberID:   member.MemberID,
			SourceName: member.FolderName,
			WorkCode:   "RJ00000001",
			RawName:    target,
			TargetName: target,
			Action:     "rename",
		})
		return &workset.PlanDetail{
			Plan:  workset.Plan{RootPath: detailRoot(member), TaskSchemaVersion: 1},
			Steps: []workset.PlanStepRecord{{PolicySchemaVersion: 1, PolicyJSON: legacyPolicy}},
			Roots: []workset.PlanRootRecord{{RootIndex: 0, RootPath: member.FolderPath, RootStatus: "ok"}},
			Components: []workset.PlanComponentRecord{
				{ComponentIndex: 0, ComponentID: member.MemberID, RootIndex: 0, OutcomeJSON: string(o), Status: "ok"},
			},
		}
	}

	// Legacy review normalizes policy so strip_* never leaks onto wire responses.
	review, err := task.ReviewRevision(
		workset.RevisionFacts{Detail: buildPlan("Title 【特典】 Vol.2", "[RJ00000001] Title  Vol.2")},
	)
	if err != nil {
		t.Fatal(err)
	}
	wirecheck.AssertSchema(t, "dirrename_Common", review.Payload)

	// Old double-spaced frozen outcome evaluates as stale under collapsed-space rules.
	staleSpaces, err := task.EvaluateRevision(t.Context(), workset.RevisionFacts{
		Detail: buildPlan("Title 【特典】 Vol.2", "[RJ00000001] Title  Vol.2"),
	})
	if err != nil || !staleSpaces.InputMoved {
		t.Fatalf("double-space legacy plan = %+v err=%v", staleSpaces, err)
	}

	// Interleaved ~ and ～ (legacy left-to-right regex gave Titlec～; ordered [～…～,~…~] gives Title~a).
	_, tildeTask, tildeMember := fixture(t, "Title~a～b~c～")
	tildeDetail := buildPlan("Title~a～b~c～", "[RJ00000001] Titlec～")
	tildeDetail.Plan.RootPath = detailRoot(tildeMember)
	tildeDetail.Roots[0].RootPath = tildeMember.FolderPath
	tildeDetail.Components[0].OutcomeJSON = `{"member_id":"member-1","source_name":"RJ000001 old","work_code":"RJ00000001","raw_name":"[RJ00000001] Titlec～","target_name":"[RJ00000001] Titlec～","action":"rename"}`
	staleTilde, err := tildeTask.EvaluateRevision(t.Context(), workset.RevisionFacts{Detail: tildeDetail})
	if err != nil || !staleTilde.InputMoved {
		t.Fatalf("interleaved-tilde legacy plan = %+v err=%v", staleTilde, err)
	}
}
