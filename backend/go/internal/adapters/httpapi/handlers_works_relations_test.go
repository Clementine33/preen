package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Clementine33/preen/backend/internal/adapters/httpapi"
	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/works"
)

func TestStandalonePageResolvedByLaterEditionImport(t *testing.T) {
	const path = "/api/v1/works/RJ01018467"
	var hold func(string, string)
	handler := newTestServer(t, func(d *httpapi.Dependencies, repo *sqlite.Repository) {
		wireWorks(d, repo)
		lib, err := repo.CreateLibrary("music", "/music")
		if err != nil {
			t.Fatal(err)
		}
		hold = func(id, title string) {
			seedHTTPWork(t, repo, id, title)
			if _, err := repo.DB().Exec(`INSERT INTO work_copies(id, work_id, library_id, rel_path, created_at)
				VALUES(?1, ?1, ?2, ?1, ?3)`, id, lib.ID, stamp); err != nil {
				t.Fatal(err)
			}
		}
	})
	hold("RJ01018467", "简中")
	for _, payload := range []map[string]any{
		{"relations": map[string]any{"source": "dlsite", "fetched_at": stamp, "role": "original"}},
		{"editions": map[string]any{
			"source": "dlsite", "fetched_at": stamp,
			"items": []map[string]any{
				{"version_root_rj": "RJ01018238", "language": "JPN", "display_order": 1},
				{"version_root_rj": "RJ01018467", "language": "CHI_HANS", "display_order": 2},
				{"version_root_rj": "RJ01018470", "language": "CHI_HANT", "display_order": 3},
			},
		}},
	} {
		if w := doRequest(t, handler, http.MethodPut, path+"/metadata", payload, nil); w.Code != http.StatusOK {
			t.Fatal(w.Body.String())
		}
	}
	w := doRequest(t, handler, http.MethodGet, path, nil, nil)
	var detail struct {
		Relation relationBody      `json:"relation"`
		Tree     []editionSlotBody `json:"edition_tree"`
		Nodes    []treeNodeBody    `json:"relation_nodes"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	r, tree := detail.Relation, detail.Tree
	if r.Role == nil || *r.Role != "parent" || r.ParentRJ != nil || r.OriginalRJ == nil ||
		*r.OriginalRJ != "RJ01018238" {
		t.Fatal(w.Body.String())
	}
	if len(tree) != 3 || tree[0].Root.RJ != *r.OriginalRJ || tree[0].Root.IsWork || tree[0].Language != "JPN" ||
		tree[1].Root.RJ != "RJ01018467" || tree[1].Root.Role != "edition_page" ||
		len(tree[1].Translations) != 0 || tree[2].Root.RJ != "RJ01018470" {
		t.Fatalf("edition tree = %+v", tree)
	}
	if len(detail.Nodes) != 3 || detail.Nodes[1].Role != "parent" {
		t.Fatalf("relation nodes = %+v", detail.Nodes)
	}
	for _, query := range []string{"RJ01018238", "RJ01018467", "RJ01018470"} {
		assertWorks(t, doRequest(t, handler, http.MethodGet, "/api/v1/works?q="+query, nil, nil), "RJ01018467")
	}
	for _, node := range []treeNodeBody{detail.Nodes[0], detail.Nodes[2]} {
		want := "https://www.dlsite.com/maniax/work/=/product_id/" + node.RJ + ".html"
		if node.IsWork || node.Held || node.SourceURL == nil || *node.SourceURL != want {
			t.Fatalf("external node = %+v", node)
		}
		if w := doRequest(
			t,
			handler,
			http.MethodGet,
			"/api/v1/works/"+node.RJ,
			nil,
			nil,
		); w.Code != http.StatusNotFound {
			t.Fatalf("external detail %s: %d", node.RJ, w.Code)
		}
	}
	const listing = "/api/v1/works?sort=rj&direction=asc&multi_edition="
	assertWorks(t, doRequest(t, handler, http.MethodGet, listing+"true", nil, nil))
	assertWorks(t, doRequest(t, handler, http.MethodGet, listing+"false", nil, nil), "RJ01018467")
	hold("RJ01018238", "原作")
	assertWorks(t, doRequest(t, handler, http.MethodGet, listing+"true", nil, nil), "RJ01018238", "RJ01018467")
	assertWorks(t, doRequest(t, handler, http.MethodGet, listing+"false", nil, nil))
}

func TestWorkDetailExternalBridgeDeletionAndRescan(t *testing.T) {
	var repo *sqlite.Repository
	handler := newTestServer(t, func(d *httpapi.Dependencies, fixture *sqlite.Repository) {
		repo = fixture
		wireWorks(d, fixture)
		seedHTTPWork(t, repo, "RJ00000001", "translation")
		seedHTTPWork(t, repo, "RJ01289610", "page")
		catalog := works.NewService(repo, nil, nil, nil, "")
		for id, report := range map[works.WorkCode]works.ImportRelations{
			"RJ00000001": {Role: "child", ParentRJ: new("RJ01289610")},
			"RJ01289610": {Role: "parent", Language: new("CHI_HANS"), ParentRJ: new("RJ01287230"), OriginalRJ: new("RJ01287230")},
		} {
			report.Source, report.FetchedAt = "dlsite", stamp
			if _, err := catalog.ImportRelationReport(id, report); err != nil {
				t.Fatal(err)
			}
		}
		// Fetched URL text is never used for the lightweight navigation links.
		if _, err := repo.DB().
			Exec(`UPDATE works SET source_url='javascript:unsafe' WHERE id='RJ00000001'`); err != nil {
			t.Fatal(err)
		}
	})

	assertBridgePage(t, handler, true, false)
	deleted := doRequest(t, handler, http.MethodDelete, "/api/v1/works/RJ01289610", nil, nil)
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", deleted.Code, deleted.Body.String())
	}
	assertBridgePage(t, handler, false, false)
	external := doRequest(t, handler, http.MethodGet, "/api/v1/works/RJ01289610", nil, nil)
	if external.Code != http.StatusNotFound {
		t.Fatalf("external full detail: %d %s", external.Code, external.Body.String())
	}
	lib, err := repo.CreateLibrary("rescan", "/rescan")
	if err != nil {
		t.Fatal(err)
	}
	staging := sqlite.NewScanStaging(repo)
	if err := staging.WriteStagingEntries("rescan", []inventory.StagingEntry{
		{
			SessionID:  "rescan",
			RootPath:   "/rescan",
			Path:       "/rescan/RJ01289610",
			ParentPath: "/rescan",
			Name:       "RJ01289610",
			IsDir:      true,
			IsWorkRoot: true,
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := staging.MergeStaging("rescan", lib.ID, "/rescan"); err != nil {
		t.Fatal(err)
	}
	assertBridgePage(t, handler, true, true)
	local := doRequest(t, handler, http.MethodGet, "/api/v1/works/RJ01289610", nil, nil)
	if local.Code != http.StatusOK {
		t.Fatalf("rescanned full detail: %d %s", local.Code, local.Body.String())
	}
}

func TestWorkDetailReportsRejectedClaimsWithoutDrawingThem(t *testing.T) {
	handler := newTestServer(t, func(d *httpapi.Dependencies, repo *sqlite.Repository) {
		wireWorks(d, repo)
		seedHTTPWork(t, repo, "RJ00000001", "page")
		catalog := works.NewService(repo, nil, nil, nil, "")
		for id, report := range map[works.WorkCode]works.ImportRelations{
			"RJ00000001": {Role: "parent", Language: new("CHI_HANS"), ChildRJs: []string{"RJ00000002", "RJ00000003"}},
			"RJ00000002": {Role: "child", ParentRJ: new("RJ00000004")},
			"RJ00000004": {Role: "parent", ChildRJs: []string{"RJ00000003"}},
			"RJ00000005": {Role: "parent", ChildRJs: []string{"RJ00000006"}},
			"RJ00000007": {Role: "parent", ChildRJs: []string{"RJ00000006"}},
		} {
			report.Source, report.FetchedAt = "dlsite", stamp
			if _, err := catalog.ImportRelationReport(id, report); err != nil {
				t.Fatal(err)
			}
		}
	})
	response := doRequest(t, handler, http.MethodGet, "/api/v1/works/RJ00000001", nil, nil)
	if response.Code != http.StatusOK {
		t.Fatal(response.Body.String())
	}
	var detail struct {
		Tree     []editionSlotBody       `json:"edition_tree"`
		Warnings []works.RelationWarning `json:"relation_warnings"`
		Nodes    []treeNodeBody          `json:"relation_nodes"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Tree) != 0 || len(detail.Nodes) != 1 || len(detail.Warnings) != 2 ||
		detail.Warnings[0].Code != works.CodeRelationConflict ||
		detail.Warnings[0].WorkID != "RJ00000002" ||
		detail.Warnings[1].Code != works.CodeRelationAmbiguous ||
		detail.Warnings[1].WorkID != "RJ00000003" {
		t.Fatalf("rejected claims: %+v", detail)
	}
}

func assertBridgePage(t *testing.T, handler http.Handler, collected, held bool) {
	t.Helper()
	response := doRequest(t, handler, http.MethodGet, "/api/v1/works/RJ00000001", nil, nil)
	if response.Code != http.StatusOK {
		t.Fatal(response.Body.String())
	}
	var detail struct {
		Relation relationBody            `json:"relation"`
		Nodes    []treeNodeBody          `json:"relation_nodes"`
		Tree     []editionSlotBody       `json:"edition_tree"`
		Warnings []works.RelationWarning `json:"relation_warnings"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Relation.ParentRJ == nil || *detail.Relation.ParentRJ != "RJ01289610" ||
		detail.Relation.OriginalRJ == nil ||
		*detail.Relation.OriginalRJ != "RJ01287230" ||
		len(detail.Nodes) != 3 ||
		len(detail.Warnings) != 0 {
		t.Fatalf("bridge: %+v", detail)
	}
	page := detail.Nodes[2]
	if page.RJ != "RJ01289610" || page.IsWork != collected || page.Held != held || page.Language == nil ||
		*page.Language != "CHI_HANS" ||
		*page.Relation.ParentRJ != "RJ01287230" ||
		page.SourceURL == nil ||
		*page.SourceURL != "https://www.dlsite.com/maniax/work/=/product_id/RJ01289610.html" {
		t.Fatalf("page: %+v", page)
	}
	if detail.Nodes[1].Language != nil || detail.Nodes[1].Relation.Role != nil {
		t.Fatalf("unknown original: %+v", detail.Nodes[1])
	}
	if *detail.Nodes[0].SourceURL != "https://www.dlsite.com/maniax/work/=/product_id/RJ000001.html" {
		t.Fatalf("unsafe source link: %+v", detail.Nodes[0])
	}
	if len(detail.Tree) != 2 || detail.Tree[1].Root.IsWork != collected || detail.Tree[1].Root.Held != held {
		t.Fatalf("tree: %+v", detail.Tree)
	}
}
