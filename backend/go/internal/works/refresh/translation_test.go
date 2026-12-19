package refresh_test

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/scraper"
	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

type rejectedCoreBackup struct{}

func (rejectedCoreBackup) FetchASMR(context.Context, works.WorkCode, string) (refresh.Snapshot, error) {
	rejected := make(map[works.DataGroup]string)
	rejected[works.GroupCore] = "invalid title"
	return refresh.Snapshot{Rejected: rejected}, nil
}

func TestLocalizedTitleFailureReportsRejectedBackup(t *testing.T) {
	repo, cat := catalog(t, string(familyOriginal))
	source := newPreviewSource()
	source.staticErr[string(familyOriginal)+":ja-jp"] = refresh.ErrSourceUnavailable
	result, err := refresh.NewService(cat, repo, source, rejectedCoreBackup{}).Refresh(t.Context(),
		refresh.Request{WorkCodes: []string{string(familyOriginal)}, Mode: refresh.RefreshAll, Locale: "zh-cn"})
	if err != nil || len(result.Works) != 1 {
		t.Fatalf("refresh = %+v, %v", result, err)
	}
	for _, issue := range result.Works[0].Issues {
		if issue.Code == "GROUP_UNAVAILABLE" && issue.Group == works.GroupCore &&
			strings.Contains(issue.Message, "asmr_one: invalid title") {
			return
		}
	}
	t.Fatalf("missing backup rejection: %+v", result.Works[0].Issues)
}

func TestChineseTranslationRefreshFollowsAncestorsAndSeparatesTagLocale(t *testing.T) {
	for _, scenario := range []struct{ language, locale, title string }{
		{"CHI_HANS", "", "简体中文版标题"},
		{"CHI_HANS", "ja-jp", "简体中文版标题"},
		{"CHI_HANS", "zh-cn", "简体中文版标题"},
		{"CHI_HANS", "zh-tw", "简体中文版标题"},
		{"CHI_HANT", "ja-jp", "繁體中文版標題"},
		{"CHI_HANT", "zh-cn", "繁體中文版標題"},
		{"CHI_HANT", "zh-tw", "繁體中文版標題"},
	} {
		t.Run(scenario.language+"/"+scenario.locale, func(t *testing.T) {
			tagLocale := cmp.Or(scenario.locale, "zh-cn")
			repo, cat := catalog(t, "RJ01449056")
			server := translationServer(t, false, scenario.language)
			client := scraper.New(&http.Client{Transport: localTransport{server}})
			result, err := refresh.NewService(cat, repo, client, client).Refresh(t.Context(), refresh.Request{
				WorkCodes: []string{"RJ01449056"}, Mode: refresh.RefreshAll, Locale: scenario.locale,
			})
			if err != nil || len(result.Works) != 1 || len(result.Works[0].Issues) != 0 {
				t.Fatalf("refresh: %+v, %v", result, err)
			}
			for _, id := range []works.WorkCode{"RJ01449055", "RJ01407907", "RJ09999999"} {
				if _, e := cat.Detail(id); e == nil || e.Code != works.CodeWorkNotFound {
					t.Fatalf("external %s became collected: %v", id, e)
				}
			}
			detail, e := cat.Detail("RJ01449056")
			if e != nil || detail.Title == nil || *detail.Title != scenario.title || detail.CircleName == nil ||
				*detail.CircleName != "桃色CODE" ||
				len(detail.SourceTags) != 1 ||
				detail.SourceTags[0].Name != tagLocale ||
				len(detail.Editions) != 2 ||
				detail.Editions[0].Language != "JPN" || detail.Editions[0].VersionRootRJ != "RJ01407907" ||
				detail.Editions[1].Language != scenario.language || detail.Editions[1].VersionRootRJ != "RJ01449055" {
				t.Fatalf("target metadata: %+v, %v", detail, e)
			}
			child, _ := cat.Detail("RJ01449056")
			if child.Relation.ParentID == nil || *child.Relation.ParentID != "RJ01449055" ||
				child.Relation.OriginalID == nil || *child.Relation.OriginalID != "RJ01407907" {
				t.Fatalf("incomplete relation: %+v", child.Relation)
			}
		})
	}
}

func TestUnavailableOriginalPreservesTranslationCore(t *testing.T) {
	repo, cat := catalog(t, "RJ01449056")
	title := "saved title"
	if _, err := cat.Import("RJ01449056", works.ImportRequest{Core: &works.ImportCore{
		Source: "dlsite", FetchedAt: "2020-01-01T00:00:00.000000000Z", Title: &title,
		Circle: &works.ImportCircle{Name: "saved circle"},
	}}); err != nil {
		t.Fatal(err)
	}
	server := translationServer(t, true, "CHI_HANS")
	client := scraper.New(&http.Client{Transport: localTransport{server}})
	result, err := refresh.NewService(cat, repo, client, client).Refresh(t.Context(), refresh.Request{
		WorkCodes: []string{"RJ01449056"}, Mode: refresh.RefreshAll,
	})
	if err != nil || len(result.Works[0].Issues) == 0 {
		t.Fatalf("unreported failure: %+v, %v", result, err)
	}
	detail, e := cat.Detail("RJ01449056")
	if e != nil || detail.Title == nil || *detail.Title != title || detail.CircleName == nil ||
		*detail.CircleName != "saved circle" || detail.DLCount == nil || *detail.DLCount != 12 {
		t.Fatalf("failed original overwrote core or lost sales: %+v, %v", detail, e)
	}
}

// Two pages claim the work and no source reports on it, so its upstream stays unknown.
func TestUnknownUpstreamKeepsCoreWithoutCircle(t *testing.T) {
	const id = "RJ01449056"
	repo, cat := catalog(t, id)
	for _, page := range []works.WorkCode{"RJ01449055", "RJ01449058"} {
		if _, err := cat.ImportRelationReport(page, works.ImportRelations{
			Source: "dlsite", FetchedAt: "2020-01-01T00:00:00.000000000Z",
			Role: "parent", Language: new("CHI_HANS"), ChildRJs: []string{id},
		}); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/maniax/api/=/product.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`[{"workno":"RJ01449056","product_name":"title","maker_name":"translator"}]`))
	}))
	defer server.Close()
	client := scraper.New(&http.Client{Transport: localTransport{server}})
	if _, err := refresh.NewService(cat, repo, client, client).Refresh(t.Context(), refresh.Request{
		WorkCodes: []string{id}, Mode: refresh.RefreshAll,
	}); err != nil {
		t.Fatal(err)
	}
	detail, refusal := cat.Detail(id)
	if refusal != nil || detail.Title == nil || *detail.Title != "title" || detail.CircleName != nil {
		t.Fatalf("detail: %+v, %v", detail, refusal)
	}
}

func TestSelectedTranslationsShareOriginalRequestsAndDoNotCrawlSiblings(t *testing.T) {
	for _, names := range [][]string{{"RJ01449056"}, {"RJ01449056", "RJ01449057"}} {
		t.Run(strings.Join(names, ","), func(t *testing.T) {
			repo, cat := catalog(t, names...)
			server := translationServer(t, false, "CHI_HANS")
			transport := &countingTransport{local: localTransport{server}, calls: map[string]int{}}
			client := scraper.New(&http.Client{Transport: transport})
			result, err := refresh.NewService(cat, repo, client, client).Refresh(t.Context(), refresh.Request{
				WorkCodes: names, Mode: refresh.RefreshAll,
			})
			if err != nil || len(result.Works) != len(names) {
				t.Fatalf("refresh: %+v, %v", result, err)
			}
			if transport.calls["RJ01407907:ja-jp"] != 1 {
				t.Fatalf("original snapshot was fetched repeatedly: %v", transport.calls)
			}
			if len(names) == 1 && transport.calls["RJ01449057:ja-jp"] != 0 {
				t.Fatal("unselected sibling was fetched")
			}
		})
	}
}

type countingTransport struct {
	local localTransport
	mu    sync.Mutex
	calls map[string]int
}

func (r *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if id := req.URL.Query().Get("workno"); id != "" {
		r.mu.Lock()
		r.calls[id+":"+req.URL.Query().Get("locale")]++
		r.mu.Unlock()
	}
	return r.local.RoundTrip(req)
}

func translationServer(t *testing.T, failOriginal bool, language string) *httptest.Server {
	t.Helper()
	reports := map[string]map[string]any{
		"RJ01407907": {"is_original": true},
		"RJ01449055": {"is_parent": true, "original_workno": "RJ01407907", "lang": language,
			"child_worknos": []string{"RJ01449056", "RJ01449057"}},
		"RJ01449056": {"is_child": true, "original_workno": "RJ01407907", "parent_workno": "RJ01449055",
			"lang": language},
		"RJ01449057": {"is_child": true, "original_workno": "RJ01407907", "parent_workno": "RJ01449055",
			"lang": language},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/maniax-touch/product/info/ajax" {
			out := map[string]any{}
			for id := range strings.SplitSeq(r.URL.Query().Get("product_id"), ",") {
				if reports[id] == nil {
					t.Errorf("unrequested sibling fetched: %s", id)
				}
				out[id] = map[string]any{"translation_info": reports[id], "dl_count": 12}
			}
			_ = json.NewEncoder(w).Encode(out)
			return
		}
		id := r.URL.Query().Get("workno")
		if r.URL.Path != "/maniax/api/=/product.json" || reports[id] == nil || failOriginal && id == "RJ01407907" {
			http.NotFound(w, r)
			return
		}
		locale := r.URL.Query().Get("locale")
		title, circle := "日本語タイトル", "translator"
		if id != "RJ01407907" {
			if language == "CHI_HANS" && locale == "zh-cn" {
				title = "简体中文版标题"
			}
			if language == "CHI_HANT" && locale == "zh-tw" {
				title = "繁體中文版標題"
			}
		}
		if id == "RJ01407907" {
			circle = "桃色CODE"
			if locale != "ja-jp" {
				circle = "localized original circle"
			}
		}
		_ = json.NewEncoder(w).Encode([]any{map[string]any{
			"workno": id, "product_name": title, "maker_id": "RG" + id, "maker_name": circle,
			"genres": []any{map[string]any{"id": 68, "name": locale}}, "creaters": map[string]any{},
			"translation_info": reports[id], "language_editions": []any{
				map[string]any{"workno": "RJ01407907", "lang": "JPN", "display_order": 1},
				map[string]any{"workno": "RJ01449055", "lang": language, "display_order": 2},
				map[string]any{"workno": "RJ09999999", "lang": "ENG"},
			},
		}})
	}))
	t.Cleanup(server.Close)
	return server
}

func TestTemporaryOriginalCircleDoesNotImportCollectedOriginalMetadata(t *testing.T) {
	repo, cat := catalog(t, "RJ01449056", "RJ01407907")
	server := translationServer(t, false, "CHI_HANS")
	source := scraper.New(&http.Client{Transport: localTransport{server}})
	result, err := refresh.NewService(cat, repo, source, source).
		Refresh(t.Context(), refresh.Request{WorkCodes: []string{"RJ01449056"}, Mode: refresh.RefreshAll})
	if err != nil || len(result.Works[0].Issues) != 0 {
		t.Fatalf("refresh: %+v, %v", result, err)
	}
	original, refusal := cat.Detail("RJ01407907")
	if refusal != nil || original.Title != nil || original.CoverURL != nil || original.DLCount != nil ||
		len(original.SourceTags) != 0 {
		t.Fatalf("temporary original page persisted: %+v, %v", original, refusal)
	}
	states, err := repo.MetadataStates(t.Context(), []works.WorkCode{"RJ01407907"})
	if err != nil || len(states["RJ01407907"]) != 0 {
		t.Fatalf("original source groups imported: %+v, %v", states, err)
	}
	target, refusal := cat.Detail("RJ01449056")
	if refusal != nil || target.Relation.ParentID == nil || *target.Relation.ParentID != "RJ01449055" ||
		target.Relation.OriginalID == nil ||
		*target.Relation.OriginalID != "RJ01407907" {
		t.Fatalf("relationship skipped version page: %+v, %v", target, refusal)
	}
}

// Synthetic static and dynamic replies for a subtitled Japanese product.
func TestSubtitledOriginalEditionsInPreviewAndRefresh(t *testing.T) {
	const id = works.WorkCode("RJ00305407")
	repo, cat := catalog(t, string(id))
	setTagLocale(t, repo, "ja-jp")
	server := subtitledOriginalServer(t)
	client := scraper.New(&http.Client{Transport: localTransport{server}})
	want := []works.WorkCode{id, "RJ00403014", "RJ00403030"}
	languages := []string{"JPN", "CHI_HANS", "CHI_HANT"}
	labels := []string{"日本語", "简体中文", "繁體中文"}
	check := func(slots []works.EditionSlot) {
		t.Helper()
		if len(slots) != len(want) {
			t.Fatalf("slots = %+v", slots)
		}
		for i, slot := range slots {
			if slot.Root.RJ != want[i] || slot.Language != languages[i] || len(slot.Translations) != 0 {
				t.Errorf("slot %d = %+v", i, slot)
			}
		}
	}
	check(preview(t, repo, client, id).EditionTree)
	kept, found, err := repo.PreviewSnapshot(t.Context(), id, "ja-jp", time.Time{})
	if err != nil || !found || kept.Editions == nil || !slices.Equal(kept.Editions.Options, languages) ||
		len(kept.Editions.Declarations) != 3 || kept.Editions.Declarations[0].Language != "JPN,CHI_HANS,CHI_HANT" {
		t.Fatalf("cached declarations = %+v, %v", kept.Editions, err)
	}
	result, err := refresh.NewService(cat, repo, client, client).Refresh(t.Context(), refresh.Request{
		WorkCodes: []string{string(id)}, Mode: refresh.FillMissing, Locale: "ja-jp",
	})
	if err != nil || len(result.Works) != 1 || len(result.Works[0].Issues) != 0 {
		t.Fatalf("refresh: %+v, %v", result, err)
	}
	detail, refusal := cat.Detail(id)
	if refusal != nil || detail.Language == nil || *detail.Language != "CHI_HANS" || len(detail.Editions) != 3 {
		t.Fatalf("detail: %+v, %v", detail, refusal)
	}
	check(detail.EditionTree)
	for i, item := range detail.Editions {
		if item.VersionRootRJ != want[i] || item.Language != languages[i] || item.DisplayOrder != i+1 ||
			item.EditionID == nil || *item.EditionID != "77" || item.Label == nil || *item.Label != labels[i] {
			t.Errorf("stored edition %d = %+v", i, item)
		}
	}
}

func subtitledOriginalServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/maniax/api/=/product.json":
			if r.URL.Query().Get("workno") != "RJ305407" {
				t.Errorf("unexpected duplicate lookup: %s", r.URL)
			}
			_, _ = w.Write([]byte(`[{"workno":"RJ305407","product_name":"作品","maker_name":"社団",
				"options":"JPN#SND#CHI_HANS#CHI_HANT","translation_info":{"is_original":true},
				"language_editions":[
					{"workno":"RJ305407","lang":"JPN,CHI_HANS,CHI_HANT","label":"日本語","display_order":1,"edition_id":77},
					{"workno":"RJ403014","lang":"CHI_HANS","label":"简体中文","display_order":2,"edition_id":"77"},
					{"workno":"RJ403030","lang":"CHI_HANT","label":"繁體中文","display_order":3}
				]}]`))
		case "/maniax-touch/product/info/ajax":
			if r.URL.Query().Get("product_id") == "RJ305407" {
				_, _ = w.Write([]byte(`{"RJ305407":{"dl_count":4,"translation_info":{"is_original":true}}}`))
				return
			}
			_, _ = w.Write([]byte(`{"RJ403014":{},"RJ403030":{}}`))
		default:
			t.Errorf("unexpected request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}
