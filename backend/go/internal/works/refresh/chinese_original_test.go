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

type reversePair struct{ root, page, slot, title string }

func (pair reversePair) check(
	t *testing.T,
	id string,
	rel works.ResolvedRelation,
	slots []works.EditionSlot,
	title, circle string,
) {
	t.Helper()
	expected := pair.title
	if id == pair.page {
		expected = "ja-jp"
		if rel.Role == nil || *rel.Role != works.RoleParent || rel.Language == nil ||
			*rel.Language != "JPN" || rel.OriginalID == nil || string(*rel.OriginalID) != pair.root ||
			rel.ParentID != nil {
			t.Fatalf("page relation = %+v", rel)
		}
	} else if rel.Role == nil || *rel.Role != works.RoleOriginal || rel.Language != nil ||
		rel.OriginalID != nil || rel.EditionLanguage == nil || *rel.EditionLanguage != pair.slot {
		t.Fatalf("original relation = %+v", rel)
	}
	if title != id+expected || circle != pair.root+"ja-jp" {
		t.Fatalf("title = %s, circle = %s", title, circle)
	}
	if len(slots) != 2 || string(slots[0].Root.RJ) != pair.page || slots[0].Language != "JPN" ||
		slots[0].Root.Role != "edition_page" || len(slots[0].Translations) != 0 || !slots[0].Held ||
		string(slots[1].Root.RJ) != pair.root || slots[1].Language != pair.slot ||
		slots[1].Root.Role != "original" || !slots[1].Held || len(slots[1].Translations) != 0 {
		t.Fatalf("%s tree = %+v", id, slots)
	}
}

// Synthetic replies exercise both independent language declarations and
// identical multilingual declarations distinguished only by localized labels.
func TestChineseOriginalAndJapanesePage(t *testing.T) {
	t.Parallel()
	for _, pair := range []reversePair{
		{"RJ01181357", "RJ01257790", "CHI_HANS", "zh-cn"},
		{"RJ01154500", "RJ01638951", "CHI_HANT", "zh-tw"},
	} {
		for _, locale := range []string{"ja-jp", "zh-cn", "zh-tw"} {
			t.Run(pair.root+"/"+locale, func(t *testing.T) {
				t.Parallel()
				repo, cat := catalog(t, pair.root, pair.page)
				setTagLocale(t, repo, locale)
				client := reverseSource(t, pair.root, pair.page, locale == "zh-tw")
				ids := []string{pair.page, pair.root}
				for _, id := range ids {
					got := preview(t, repo, client, works.WorkCode(id))
					pair.check(t, id, got.Relation, got.EditionTree, *got.Core.Title, got.Core.Circle.Name)
				}
				service := refresh.NewService(cat, repo, client, client)
				for _, mode := range []refresh.Mode{refresh.FillMissing, refresh.RefreshAll, refresh.RefreshDynamic} {
					result, err := service.Refresh(
						t.Context(),
						refresh.Request{WorkCodes: ids, Locale: locale, Mode: mode},
					)
					if err != nil || len(result.Works) != len(ids) {
						t.Fatalf("%s: %+v %v", mode, result, err)
					}
					for _, item := range result.Works {
						detail, refusal := cat.Detail(item.WorkCode)
						if refusal != nil || len(item.Issues) != 0 || len(item.Outcome.Warnings) != 0 ||
							len(detail.SourceTags) != 1 || detail.SourceTags[0].Name != locale ||
							len(detail.Editions) != 2 || detail.Editions[0].Listed != nil {
							t.Fatalf("%s: %+v %+v %v", mode, item, detail, refusal)
						}
						pair.check(
							t,
							string(item.WorkCode),
							detail.Relation,
							detail.EditionTree,
							*detail.Title,
							*detail.CircleName,
						)
					}
				}
			})
		}
	}
}

func reverseSource(t *testing.T, root, page string, explicit bool) *scraper.Client {
	t.Helper()
	weak := map[string]any{"is_original": true}
	info := map[string]any{root: weak, page: weak}
	if explicit {
		info[page] = map[string]any{"is_parent": true, "original_workno": root, "lang": "JPN"}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path == "/maniax-touch/product/info/ajax" {
			if q.Get("product_id") != root+","+page {
				t.Errorf("unexpected listing check: %s", r.URL)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				root: map[string]any{"dl_count": 12, "translation_info": info[root]},
				page: map[string]any{"dl_count": 12, "translation_info": info[page]},
			})
			return
		}
		id, locale := q.Get("workno"), q.Get("locale")
		zh, ja := "CHI_HANT,CHI_HANS", "JPN"
		label, japanese := "中文", "日本語"
		if root == "RJ01154500" {
			zh, ja = "JPN,CHI_HANS,CHI_HANT", "JPN,CHI_HANS,CHI_HANT"
			label = map[string]string{"ja-jp": "繁体中文", "zh-cn": "繁体中文", "zh-tw": "繁體中文"}[locale]
			japanese = map[string]string{"ja-jp": "日本語", "zh-cn": "日语", "zh-tw": "日語"}[locale]
		}
		lang := map[string]string{root: zh, page: ja}[id]
		_ = json.NewEncoder(w).Encode([]any{map[string]any{
			"workno": id, "product_name": id + locale, "maker_name": id + locale, "translation_info": info[id],
			"genres": []any{map[string]any{"id": 1, "name": locale}}, "options": strings.ReplaceAll(lang, ",", "#"),
			"language_editions": []any{
				map[string]any{"workno": page, "lang": ja, "label": japanese, "display_order": 2},
				map[string]any{"workno": root, "lang": zh, "label": label, "display_order": 1},
			},
		}})
	}))
	t.Cleanup(server.Close)
	return scraper.New(&http.Client{Transport: localTransport{server}})
}

func TestOriginalTitleWithoutEditionList(t *testing.T) {
	const id = "RJ01181357"
	for options, want := range map[string]struct{ locale, title, listed string }{
		"CHI_HANS#SND": {"zh-cn", "CHI_HANS", "CHI_HANS"},
		"CHI_HANT":     {"zh-tw", "CHI_HANT", "CHI_HANT"},
		"JPN#CHI_HANS": {"ja-jp", "JPN", "CHI_HANS"},
	} {
		t.Run(options, func(t *testing.T) {
			repo, cat := catalog(t, id)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/ajax") {
					_, _ = w.Write([]byte(`{"RJ01181357":{"dl_count":7,"translation_info":{"is_original":true}}}`))
					return
				}
				locale := r.URL.Query().Get("locale")
				_ = json.NewEncoder(w).Encode([]any{
					map[string]any{
						"workno":            id,
						"options":           options,
						"product_name":      locale,
						"maker_name":        locale,
						"language_editions": []any{},
						"translation_info":  map[string]any{"is_original": true},
					},
				})
			}))
			t.Cleanup(server.Close)
			source := scraper.New(&http.Client{Transport: localTransport{server}})
			got := preview(t, repo, source, id)
			if got.Core.TitleLanguage == nil || *got.Core.TitleLanguage != want.title ||
				*got.Core.Title != want.locale || got.Core.Circle.Name != "ja-jp" || len(got.EditionTree) != 0 {
				t.Fatalf("preview = %+v", got)
			}
			service := refresh.NewService(cat, repo, source, source)
			for _, mode := range []refresh.Mode{refresh.FillMissing, refresh.RefreshDynamic} {
				result, err := service.Refresh(t.Context(), refresh.Request{Mode: mode, WorkCodes: []string{id}})
				if err != nil || len(result.Works) != 1 || len(result.Works[0].Issues) != 0 {
					t.Fatalf("refresh: %+v, %v", result, err)
				}
				detail, refusal := cat.Detail(id)
				if refusal != nil || detail.TitleLanguage == nil || *detail.TitleLanguage != want.title ||
					detail.Title == nil || *detail.Title != want.locale || detail.Language == nil ||
					*detail.Language != want.listed || len(detail.EditionTree) != 0 {
					t.Fatalf("%s: %+v, %v", mode, detail, refusal)
				}
			}
		})
	}
}

func TestChineseOriginalUnavailableJapaneseCircle(t *testing.T) {
	const id = works.WorkCode("RJ01181357")
	repo, cat := catalog(t, string(id))
	if _, refusal := cat.Import(id, works.ImportRequest{Core: &works.ImportCore{
		Source:    "dlsite",
		FetchedAt: "2020-01-01T00:00:00.000000000Z",
		Title:     new("saved"),
		Circle:    &works.ImportCircle{Name: "saved circle"},
	}}); refusal != nil {
		t.Fatal(refusal)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/maniax-touch/product/info/ajax":
			_, _ = w.Write([]byte(`{"RJ01181357":{"dl_count":7,"translation_info":{"is_original":true}}}`))
		case r.URL.Query().Get("locale") == "zh-cn":
			_, _ = w.Write([]byte(`[{"workno":"RJ01181357","product_name":"中文","maker_name":"中文社团","options":"CHI_HANS",
				"translation_info":{"is_original":true},"language_editions":[]}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	client := scraper.New(&http.Client{Transport: localTransport{server}})
	got := preview(t, repo, client, id)
	if got.Core.Circle != nil || *got.Core.Title != "中文" {
		t.Fatalf("preview %+v", got)
	}
	result, err := refresh.NewService(cat, repo, client, client).
		Refresh(t.Context(), refresh.Request{WorkCodes: []string{string(id)}, Mode: refresh.RefreshAll})
	if err != nil || len(result.Works[0].Issues) == 0 || result.Works[0].Issues[0].Code != "ORIGINAL_UNAVAILABLE" {
		t.Fatalf("refresh %+v %v", result, err)
	}
	detail, refusal := cat.Detail(id)
	if refusal != nil || *detail.Title != "saved" || *detail.CircleName != "saved circle" || *detail.DLCount != 7 {
		t.Fatalf("detail %+v %v", detail, refusal)
	}
}
