package refresh_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Clementine33/preen/backend/internal/adapters/scraper"
	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

// Synthetic DLsite responses. Only the first sample's complete set of numbers
// is known. The other samples reuse its root and sibling to exercise both forms.
func standaloneSource(t *testing.T, raw string, offline bool) *scraper.Client {
	t.Helper()
	weak := map[string]any{"is_original": true, "child_worknos": []string{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path == "/maniax-touch/product/info/ajax" {
			rows := map[string]any{}
			for id := range strings.SplitSeq(q.Get("product_id"), ",") {
				if id != raw && id != "RJ01018470" {
					t.Errorf("unexpected dynamic lookup %s", id)
				}
				rows[id] = map[string]any{"dl_count": 17, "translation_info": weak}
			}
			_ = json.NewEncoder(w).Encode(rows)
			return
		}
		id, locale := q.Get("workno"), q.Get("locale")
		if id == "RJ01018238" {
			if locale != "ja-jp" {
				t.Errorf("circle locale %s", locale)
			}
			if offline {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(
				[]byte(
					`[{"workno":"RJ01018238","translation_info":{"is_original":true},"product_name":"原作","maker_name":"原作社団"}]`,
				),
			)
			return
		}
		if id != raw {
			t.Errorf("unexpected lookup %s", r.URL)
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]any{map[string]any{
			"workno": id, "product_name": "title " + locale, "options": "CHI_HANS#SND", "maker_name": "版本页",
			"genres": []any{map[string]any{"id": 68, "name": locale}}, "translation_info": weak,
			"language_editions": []any{
				map[string]any{"workno": "RJ01018470", "display_order": 3, "lang": "CHI_HANT"},
				map[string]any{"workno": raw, "display_order": 2, "lang": "CHI_HANS"},
				map[string]any{"workno": "RJ01018238", "display_order": 1, "lang": "JPN"},
			},
		}})
	}))
	t.Cleanup(server.Close)
	return scraper.New(&http.Client{Transport: localTransport{server}})
}

func TestStandalonePagePreviewRefreshAndDynamic(t *testing.T) {
	for raw, locale := range map[string]string{"RJ01018467": "ja-jp", "RJ01772603": "zh-cn", "RJ309367": "zh-tw"} {
		t.Run(raw, func(t *testing.T) {
			id, _ := works.ParseWorkCode(raw)
			repo, cat := catalog(t, string(id))
			setTagLocale(t, repo, locale)
			client := standaloneSource(t, raw, false)
			got := preview(t, repo, client, id)
			checkStandalone(t, id, got.Relation, got.EditionTree)
			if got.Core.Circle == nil || got.Core.Circle.Name != "原作社団" || *got.Core.Title != "title zh-cn" ||
				rowCount(t, repo, "relation_reports") != 0 || rowCount(t, repo, "edition_evidence") != 0 {
				t.Fatalf("preview %+v", got)
			}
			service := refresh.NewService(cat, repo, client, client)
			for _, mode := range []refresh.Mode{refresh.FillMissing, refresh.RefreshAll, refresh.RefreshDynamic} {
				result, err := service.Refresh(
					t.Context(),
					refresh.Request{WorkCodes: []string{raw}, Locale: locale, Mode: mode},
				)
				if err != nil || len(result.Works[0].Issues) != 0 || len(result.Works[0].Outcome.Warnings) != 0 {
					t.Fatalf("%s %+v: %v", mode, result, err)
				}
				detail, refusal := cat.Detail(id)
				if refusal != nil || detail.Title == nil || *detail.Title != "title zh-cn" ||
					detail.CircleName == nil ||
					*detail.CircleName != "原作社団" ||
					len(detail.SourceTags) != 1 ||
					detail.SourceTags[0].Name != locale ||
					rowCount(t, repo, "relation_reports") != 1 {
					t.Fatalf("%s %+v: %v", mode, detail, refusal)
				}
				checkStandalone(t, id, detail.Relation, detail.EditionTree)
			}
		})
	}
}

func TestStandalonePagePreviewClearsEarlierChildren(t *testing.T) {
	const id works.WorkCode = "RJ01018467"
	repo, cat := catalog(t, string(id))
	if _, err := cat.ImportRelationReport(id, works.ImportRelations{
		Source: "dlsite", FetchedAt: "2020-01-01T00:00:00.000000000Z", Role: "original",
		ChildRJs: []string{"RJ01018468"},
	}); err != nil {
		t.Fatal(err)
	}
	client := standaloneSource(t, string(id), false)
	for range 2 {
		got := preview(t, repo, client, id)
		checkStandalone(t, id, got.Relation, got.EditionTree)
	}
	result, err := refresh.NewService(cat, repo, client, client).
		Refresh(t.Context(), refresh.Request{WorkCodes: []string{string(id)}, Mode: refresh.RefreshAll})
	if err != nil || len(result.Works[0].Issues) != 0 {
		t.Fatalf("refresh %+v: %v", result, err)
	}
	detail, refusal := cat.Detail(id)
	if refusal != nil {
		t.Fatal(refusal)
	}
	checkStandalone(t, id, detail.Relation, detail.EditionTree)
}

func TestUnlabeledBilingualPageFindsJapaneseOriginal(t *testing.T) {
	const root, page = "RJ01018238", "RJ01018467"
	repo, cat := catalog(t, root)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/ajax") {
			if r.URL.Query().Get("product_id") == page {
				_, _ = w.Write([]byte(`{"RJ01018467":{}}`))
				return
			}
			_, _ = w.Write([]byte(`{"RJ01018238":{"dl_count":1,"translation_info":{"is_original":true}}}`))
			return
		}
		_, _ = w.Write([]byte(`[{"workno":"RJ01018238","product_name":"作品","maker_name":"社団",
			"options":"JPN","translation_info":{"is_original":true},"language_editions":[
				{"workno":"RJ01018467","lang":"JPN,CHI_HANS","display_order":2},
				{"workno":"RJ01018238","lang":"JPN","display_order":1}
			]}]`))
	}))
	t.Cleanup(server.Close)
	client := scraper.New(&http.Client{Transport: localTransport{server}})
	if slots := preview(t, repo, client, root).EditionTree; len(slots) != 2 || slots[1].Root.RJ != page {
		t.Fatalf("preview slots: %+v", slots)
	}
	result, err := refresh.NewService(cat, repo, client, client).Refresh(t.Context(), refresh.Request{
		WorkCodes: []string{root}, Mode: refresh.RefreshAll, Locale: "ja-jp",
	})
	if err != nil || len(result.Works) != 1 || len(result.Works[0].Issues) != 0 {
		t.Fatalf("refresh: %+v, %v", result, err)
	}
	got, refusal := cat.List(works.Filter{Query: new(page)})
	if refusal != nil || len(got.Works) != 1 || got.Works[0].ID != root {
		t.Errorf("lookup: %+v, %v", got, refusal)
	}
	detail, refusal := cat.Detail(root)
	if refusal != nil || len(detail.Editions) != 2 || len(detail.EditionTree) != 2 ||
		detail.EditionTree[1].Language != "CHI_HANS" || detail.EditionTree[1].Root.RJ != page {
		t.Fatalf("detail: %+v, %v", detail, refusal)
	}
}

func TestStandalonePageUnavailableOriginal(t *testing.T) {
	const id = works.WorkCode("RJ01018467")
	repo, cat := catalog(t, string(id))
	client := standaloneSource(t, string(id), true)
	if got := preview(t, repo, client, id); got.Core.Circle != nil || *got.Core.Title != "title zh-cn" {
		t.Fatalf("preview %+v", got)
	}
	if _, err := cat.Import(id, works.ImportRequest{Core: &works.ImportCore{
		Source: "dlsite", FetchedAt: "2020-01-01T00:00:00.000000000Z", Title: new("saved"),
	}}); err != nil {
		t.Fatal(err)
	}
	result, err := refresh.NewService(cat, repo, client, client).
		Refresh(t.Context(), refresh.Request{WorkCodes: []string{string(id)}, Mode: refresh.RefreshAll})
	if err != nil || len(result.Works[0].Issues) == 0 || result.Works[0].Issues[0].Code != "ORIGINAL_UNAVAILABLE" {
		t.Fatalf("%+v %v", result, err)
	}
	detail, refusal := cat.Detail(id)
	if refusal != nil || *detail.Title != "saved" || *detail.Relation.Role != works.RoleParent {
		t.Fatalf("%+v %v", detail, refusal)
	}
}

func checkStandalone(t *testing.T, id works.WorkCode, r works.ResolvedRelation, tree []works.EditionSlot) {
	t.Helper()
	if r.Role == nil || *r.Role != works.RoleParent || r.Language == nil || *r.Language != "CHI_HANS" ||
		r.ParentID != nil ||
		r.OriginalID == nil ||
		*r.OriginalID != "RJ01018238" ||
		r.EditionLanguage == nil ||
		*r.EditionLanguage != "CHI_HANS" {
		t.Fatalf("relation %+v", r)
	}
	if len(tree) != 3 || tree[0].Root.RJ != "RJ01018238" || tree[0].Root.IsWork ||
		tree[0].Root.Role != "original" ||
		tree[1].Root.RJ != id ||
		tree[1].Root.Role != "edition_page" ||
		len(tree[1].Translations) != 0 ||
		tree[2].Root.RJ != "RJ01018470" {
		t.Fatalf("tree %+v", tree)
	}
}
