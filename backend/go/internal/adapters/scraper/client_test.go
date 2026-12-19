package scraper_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/scraper"
	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestSourceRetriesAreBoundedAndChallengesStopFurtherRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		client := scraper.New(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			return response(http.StatusServiceUnavailable, `{}`), nil
		})})
		if _, err := client.FetchDynamic(context.Background(), []works.WorkCode{"RJ00000001"}, "ja-jp"); err == nil {
			t.Fatal("503 was accepted")
		}
		if calls.Load() != 3 {
			t.Fatalf("retry cap: got %d requests, want 3", calls.Load())
		}
		calls.Store(0)
		client = scraper.New(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			r := response(http.StatusForbidden, `{}`)
			r.Header.Set("Retry-After", "120")
			return r, nil
		})})
		_, _ = client.FetchDynamic(context.Background(), []works.WorkCode{"RJ00000001"}, "ja-jp")
		_, _ = client.FetchStatic(context.Background(), "RJ00000002", "ja-jp")
		if calls.Load() != 1 {
			t.Fatalf("cooling source was contacted %d times", calls.Load())
		}
		time.Sleep(61 * time.Second)
		_, _ = client.FetchStatic(context.Background(), "RJ00000002", "ja-jp")
		if calls.Load() != 1 {
			t.Fatal("Retry-After was ignored")
		}
		time.Sleep(60 * time.Second)
		_, _ = client.FetchStatic(context.Background(), "RJ00000002", "ja-jp")
		if calls.Load() != 2 {
			t.Fatal("source did not recover after cooldown")
		}
	})
}

func TestUnreachableNetworkCoolsASourceDownUntilItAnswersAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		var down atomic.Bool
		down.Store(true)
		client := scraper.New(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			if down.Load() {
				return nil, io.ErrUnexpectedEOF
			}
			return response(http.StatusOK, `{}`), nil
		})})
		ids := []works.WorkCode{"RJ00000001"}
		_, _ = client.FetchDynamic(context.Background(), ids, "ja-jp")
		_, _ = client.FetchDynamic(context.Background(), ids, "ja-jp")
		if calls.Load() != 5 {
			t.Fatalf("requests before the source cooled down: %d, want 5", calls.Load())
		}
		_, _ = client.FetchStatic(context.Background(), "RJ00000002", "ja-jp")
		if calls.Load() != 5 {
			t.Fatalf("cooling source was contacted %d times", calls.Load())
		}
		// After the cooldown a single failed probe cools it down again.
		time.Sleep(61 * time.Second)
		_, _ = client.FetchDynamic(context.Background(), ids, "ja-jp")
		if calls.Load() != 6 {
			t.Fatalf("probe after cooldown: %d requests, want 6", calls.Load())
		}
		time.Sleep(61 * time.Second)
		down.Store(false)
		if _, err := client.FetchDynamic(context.Background(), ids, "ja-jp"); err != nil {
			t.Fatalf("recovered source failed: %v", err)
		}
	})
}

func TestSourcesValidateIdentityAndBackupLocale(t *testing.T) {
	client := scraper.New(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "api.asmr.one" {
			if req.URL.Path != "/api/workInfo/1" {
				t.Errorf("backup path: %s", req.URL.Path)
			}
			cookie, err := req.Cookie("locale")
			if err != nil || cookie.Value != "zh-cn" {
				t.Errorf("locale cookie missing: %v, %v", cookie, err)
			}
			return response(
				200,
				`{"source_id":"RJ000001","title":"backup","vas":"broken","tags":[],"language_editions":[]}`,
			), nil
		}
		return response(
			200,
			`[{"workno":"RJ000002","product_name":"wrong work","genres":[],"creaters":{},"language_editions":[]}]`,
		), nil
	})})
	if _, err := client.FetchStatic(t.Context(), "RJ00000001", "zh-cn"); err == nil {
		t.Fatal("wrong work response accepted")
	}
	backup, err := client.FetchASMR(t.Context(), "RJ00000001", "zh-cn")
	if err != nil {
		t.Fatal(err)
	}
	if backup.Core != nil || backup.Editions == nil {
		t.Fatalf("malformed backup cleared credits or discarded valid editions: %+v", backup)
	}
}

func TestDynamicSplitsOversizedRequestsAndAcceptsNumericStrings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		client := scraper.New(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			ids := strings.Split(req.URL.Query().Get("product_id"), ",")
			if len(ids) > 1 {
				return response(414, `{}`), nil
			}
			b, err := json.Marshal(
				map[string]any{
					ids[0]: map[string]any{"dl_count": "42", "translation_info": map[string]bool{"is_original": true}},
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			return response(200, string(b)), nil
		})})
		result, err := client.FetchDynamic(t.Context(), []works.WorkCode{"RJ00000001", "RJ00000002"}, "ja-jp")
		if err != nil {
			t.Fatal(err)
		}
		if calls != 3 || len(result) != 2 || *result["RJ00000001"].Statistics.DLCount != 42 {
			t.Fatalf("split result: %v, requests: %d", result, calls)
		}
	})
}

// DLsite answers [] instead of {} when it has no page for any requested number.
func TestDynamicReadsAnEmptyArrayAsNoPages(t *testing.T) {
	for body, valid := range map[string]bool{
		`[]`: true, `{}`: true,
		`[{"dl_count":1}]`: false, `[null]`: false, `null`: false, `""`: false, `0`: false,
	} {
		t.Run(body, func(t *testing.T) {
			client := scraper.New(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
				return response(200, body), nil
			})})
			result, err := client.FetchDynamic(t.Context(), []works.WorkCode{"RJ00000001"}, "ja-jp")
			if len(result) != 0 || (err == nil) != valid {
				t.Fatalf("result = %v, err = %v, want valid = %v", result, err, valid)
			}
		})
	}
}

func TestMalformedCreditsNeverBecomeAnEmptySnapshot(t *testing.T) {
	for _, body := range []string{
		`[{"workno":"RJ000001","product_name":"title","genres":[],"creaters":{"voice_by":[{"id":1,"name":""}]},"language_editions":[]}]`,
		`[{"workno":"RJ000001","product_name":"title","genres":[],"creaters":{"voice_by":[{"id":{},"name":"voice"}]},"language_editions":[]}]`,
	} {
		t.Run(body, func(t *testing.T) {
			client := scraper.New(
				&http.Client{
					Transport: transportFunc(
						func(*http.Request) (*http.Response, error) { return response(200, body), nil },
					),
				},
			)
			result, err := client.FetchStatic(t.Context(), "RJ00000001", "ja-jp")
			if err != nil {
				t.Fatal(err)
			}
			if result.Core != nil || result.Editions == nil {
				t.Fatalf("malformed credits interpreted as known empty: %+v", result)
			}
		})
	}
}

func TestStaticSeparatesMainAndSampleCovers(t *testing.T) {
	client := scraper.New(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return response(
			200,
			`[{"workno":"RJ000001","product_name":"title","genres":[],"creaters":{},"image_main":{"url":"//img.dlsite.jp/main.webp","resize_url":"resize/main"},"image_thum":{"url":"//img.dlsite.jp/sample.jpg"}}]`,
		), nil
	})})
	result, err := client.FetchStatic(t.Context(), "RJ00000001", "ja-jp")
	if err != nil {
		t.Fatal(err)
	}
	if result.Core == nil || result.Core.CoverURL == nil ||
		*result.Core.CoverURL != "https://img.dlsite.jp/main.webp" ||
		result.Core.SampleCoverURL == nil ||
		*result.Core.SampleCoverURL != "https://img.dlsite.jp/sample.jpg" {
		t.Fatalf("incorrect cover mapping: %+v", result.Core)
	}
}

func TestMainURLSurvivesInvalidCoreGroup(t *testing.T) {
	client := scraper.New(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return response(
			200,
			`[{"workno":"RJ000001","product_name":"bad core","genres":[],"creaters":{"voice_by":"broken"},"image_main":{"url":"//img.dlsite.jp/main.webp"}}]`,
		), nil
	})})
	result, err := client.FetchStatic(t.Context(), "RJ00000001", "ja-jp")
	if err != nil || result.Core != nil || result.MainURL != "https://img.dlsite.jp/main.webp" {
		t.Fatalf("cover depends on valid core: %+v %v", result, err)
	}
}

func TestStaticPreservesThreeAgeCategories(t *testing.T) {
	for _, age := range []any{1, 2, 3, nil, 4, "bad"} {
		body, err := json.Marshal([]map[string]any{{"workno": "RJ000001", "product_name": "work", "age_category": age}})
		if err != nil {
			t.Fatal(err)
		}
		client := scraper.New(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
			return response(http.StatusOK, string(body)), nil
		})})
		snapshot, err := client.FetchStatic(t.Context(), "RJ00000001", "ja-jp")
		if err != nil {
			t.Fatal(err)
		}
		value, numeric := age.(int)
		if age != nil && (!numeric || value > 3) {
			if snapshot.Core != nil {
				t.Fatalf("invalid age %v overwrites core", age)
			}
			continue
		}
		if snapshot.Core == nil {
			t.Fatalf("missing core for age %v", age)
		}
		if age == nil {
			if snapshot.Core.AgeCategory != nil {
				t.Fatal("invented an unreported age")
			}
		} else if snapshot.Core.AgeCategory == nil || *snapshot.Core.AgeCategory != value ||
			snapshot.Core.NSFW == nil || *snapshot.Core.NSFW != (value == 3) {
			t.Fatalf("incorrect age %v: %+v", age, snapshot.Core)
		}
	}
}

func TestStaticSelectsDeclaredWorkLanguage(t *testing.T) {
	for _, tc := range []struct {
		options any
		want    string
	}{
		{"MS2#REV#TRI#NM", "NM"},
		{"SND#JPN#DLP#REV", "JPN"},
		{"CHI_HANT#JPN#CHI_HANS#ENG", "CHI_HANS"},
		{"JPN#CHI_HANT", "CHI_HANT"},
		{"ENG#JPN", "JPN"},
		{"ENG", "ENG"},
		{"DOT#REV", ""},
		{"NOT_NM#JPN_EXTRA", ""},
		{nil, ""},
		{42, ""},
	} {
		body, err := json.Marshal([]map[string]any{{"workno": "RJ000001", "product_name": "work", "options": tc.options,
			"translation_info": map[string]any{"is_original": true, "lang": nil}}})
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		client := scraper.New(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
			calls++
			return response(http.StatusOK, string(body)), nil
		})})
		snapshot, err := client.FetchStatic(t.Context(), "RJ00000001", "ja-jp")
		if err != nil {
			t.Fatal(err)
		}
		if calls != 1 {
			t.Fatalf("language needs extra requests: %d", calls)
		}
		if tc.options == 42 {
			if snapshot.Core != nil {
				t.Fatal("malformed options overwrites core")
			}
			continue
		}
		if snapshot.Core == nil {
			t.Fatal("missing core")
		}
		got := ""
		if snapshot.Core.Language != nil {
			got = *snapshot.Core.Language
		}
		if got != tc.want {
			t.Fatalf("options %v: got %q, want %q", tc.options, got, tc.want)
		}
		if snapshot.Relations == nil || snapshot.Relations.Language != nil {
			t.Fatal("work language leaked into relations")
		}
	}
}

func TestStaticEditionsAcceptBothShapesAndKeepOnePerLanguage(t *testing.T) {
	for _, tc := range []struct {
		id, workno string
		editions   string
		want       []string
	}{
		// Newer works send an object; keys out of order must still read in index order.
		{"RJ01150189", "RJ01150189", `{"5":{"workno":"RJ01162978","lang":"CHI_HANS","display_order":5},` +
			`"3":{"workno":"RJ01150189","lang":"JPN","display_order":1},` +
			`"10":{"workno":"RJ01163064","lang":"CHI_HANT","display_order":7}}`,
			[]string{"JPN:RJ01150189", "CHI_HANS:RJ01162978", "CHI_HANT:RJ01163064"}},
		// A duplicate language that lists the fetched work keeps it without a lookup.
		{"RJ00392965", "RJ392965", `[{"workno":"RJ371488","lang":"JPN","display_order":1},` +
			`{"workno":"RJ392960","lang":"CHI_HANS","display_order":2},` +
			`{"workno":"RJ392965","lang":"CHI_HANS","display_order":3}]`,
			[]string{"JPN:RJ371488", "CHI_HANS:RJ392965"}},
		// Only a unique Japanese-only first page disambiguates the later bilingual page.
		{"RJ00392965", "RJ392965", `[{"workno":"RJ371488","lang":"JPN","display_order":1},` +
			`{"workno":"RJ392965","lang":"CHI_HANT,JPN","label":"unknown","display_order":2}]`,
			[]string{"JPN:RJ371488", "CHI_HANT:RJ392965"}},
		{"RJ00392965", "RJ392965", `[{"workno":"RJ371488","lang":"JPN","display_order":1},` +
			`{"workno":"RJ392960","lang":"CHI_HANT","display_order":1},` +
			`{"workno":"RJ392965","lang":"JPN,CHI_HANS","display_order":2}]`,
			[]string{"JPN:RJ371488", "CHI_HANT:RJ392960"}},
		{"RJ00000001", "RJ000001", `{}`, []string{}},
	} {
		body := `[{"workno":"` + tc.workno + `","product_name":"work","language_editions":` + tc.editions + `}]`
		client := scraper.New(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
			return response(http.StatusOK, body), nil
		})})
		snapshot, err := client.FetchStatic(t.Context(), works.WorkCode(tc.id), "ja-jp")
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Editions == nil {
			t.Fatalf("%s: editions dropped", tc.id)
		}
		got := []string{}
		for _, item := range snapshot.Editions.Items {
			got = append(got, item.Language+":"+item.VersionRootRJ)
		}
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Fatalf("%s: editions %v, want %v", tc.id, got, tc.want)
		}
	}
}

// Synthetic variants of subtitled originals, including split rows for the same product.
func TestMultilingualOriginalLeavesRoomForSeparateChineseEditions(t *testing.T) {
	const hans = `{"workno":"RJ403014","lang":"CHI_HANS","display_order":2}`
	const hant = `{"workno":"RJ403030","lang":"CHI_HANT","display_order":3}`
	for _, id := range []string{"RJ305407", "RJ01293993", "RJ01416780"} {
		rj, _ := works.ParseWorkCode(id)
		original := `{"workno":"` + id + `","lang":"JPN,CHI_HANS","display_order":1}`
		also := `{"workno":"` + string(rj) + `","lang":"CHI_HANT","display_order":1}`
		for _, list := range []string{
			"[" + original + "," + also + "," + hans + "," + hant + "]",
			`{"10":` + hant + `,"4":` + hans + `,"1":` + original + `,"2":` + also + "}",
		} {
			for _, target := range []works.WorkCode{rj, "RJ00403014", "RJ00403030"} {
				client := scraper.New(
					&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
						return response(200, `[{"workno":"`+string(target)+`","language_editions":`+list+` }]`), nil
					})},
				)
				snapshot, err := client.FetchStatic(t.Context(), target, "ja-jp")
				if err != nil || snapshot.Editions == nil || snapshot.Unsettled {
					t.Fatalf("%s: snapshot = %+v, %v", target, snapshot, err)
				}
				got := []string{}
				for _, item := range snapshot.Editions.Items {
					got = append(got, item.Language+":"+item.VersionRootRJ)
				}
				if strings.Join(got, ",") != "JPN:"+id+",CHI_HANS:RJ403014,CHI_HANT:RJ403030" {
					t.Fatalf("%s: editions = %v", target, got)
				}
			}
		}
	}
}

func TestStaticResolvesDuplicateEditionsByLookingUpCandidates(t *testing.T) {
	editions := `[{"workno":"RJ371488","lang":"JPN","display_order":1},` +
		`{"workno":"RJ392960","lang":"CHI_HANS","display_order":2},` +
		`{"workno":"RJ392965","lang":"CHI_HANS","display_order":2},` +
		`{"workno":"RJ392970","lang":"CHI_HANS","display_order":3}]`
	for _, tc := range []struct {
		name       string
		candidates map[string]string
		want       string
	}{
		{"same type wins over script-only and unlisted", map[string]string{
			"RJ392960": `[{"workno":"RJ392960","work_type":"NRE"}]`,
			"RJ392965": `[{"workno":"RJ392965","work_type":"SOU"}]`,
			"RJ392970": `[]`,
		}, "RJ392965"},
		{"listed wins over unlisted", map[string]string{
			"RJ392960": `[]`,
			"RJ392965": `[{"workno":"RJ392965","work_type":"NRE"}]`,
			"RJ392970": `[{"workno":"RJ392970","work_type":"NRE"}]`,
		}, "RJ392965"},
		{"a failed lookup keeps the first listed", map[string]string{
			"RJ392960": `[{"workno":"RJ392960","work_type":"NRE"}]`,
			"RJ392965": `[{"workno":"RJ392965","work_type":"SOU"}]`,
		}, "RJ392960"},
	} {
		client := scraper.New(&http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			workno := r.URL.Query().Get("workno")
			if workno == "RJ371488" {
				return response(http.StatusOK, `[{"workno":"RJ371488","product_name":"work","work_type":"SOU",`+
					`"language_editions":`+editions+`}]`), nil
			}
			if body, ok := tc.candidates[workno]; ok {
				return response(http.StatusOK, body), nil
			}
			return response(http.StatusNotFound, ``), nil
		})})
		snapshot, err := client.FetchStatic(t.Context(), "RJ00371488", "ja-jp")
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Editions == nil {
			t.Fatalf("%s: editions dropped", tc.name)
		}
		got := []string{}
		for _, item := range snapshot.Editions.Items {
			got = append(got, item.Language+":"+item.VersionRootRJ)
		}
		if snapshot.Unsettled != (len(tc.candidates) != 3) {
			t.Fatalf("%s: unsettled = %v", tc.name, snapshot.Unsettled)
		}
		if want := "JPN:RJ371488,CHI_HANS:" + tc.want; strings.Join(got, ",") != want {
			t.Fatalf("%s: editions %v, want %s", tc.name, got, want)
		}
	}
}

// RJ232991's real list: a retired-store RE edition without a language and a
// comma-joined Chinese edition must neither fail the group nor reach storage as-is.
const retiredStoreEditions = `[{"workno":"RJ232991","lang":"JPN","display_order":1},` +
	`{"workno":"RE308437","lang":null,"label":"英語","display_order":2},` +
	`{"workno":"RJ318550","lang":"CHI_HANS,CHI_HANT","display_order":3},` +
	`{"workno":"RJ01045217","lang":"KO_KR","display_order":9}]`

func TestEditionsSkipRetiredPrefixesAndKeepOneSlotPerWork(t *testing.T) {
	const want = "JPN:RJ232991,CHI_HANS:RJ318550,KO_KR:RJ01045217"
	client := scraper.New(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "api.asmr.one" {
			return response(200, `{"source_id":"RJ232991","language_editions":`+retiredStoreEditions+`}`), nil
		}
		return response(
			200,
			`[{"workno":"RJ232991","product_name":"work","language_editions":`+retiredStoreEditions+`}]`,
		), nil
	})})
	dlsite, err := client.FetchStatic(t.Context(), "RJ00232991", "ja-jp")
	if err != nil {
		t.Fatal(err)
	}
	asmr, err := client.FetchASMR(t.Context(), "RJ00232991", "ja-jp")
	if err != nil {
		t.Fatal(err)
	}
	for name, snapshot := range map[string]refresh.Snapshot{"dlsite": dlsite, "asmr_one": asmr} {
		if snapshot.Editions == nil || len(snapshot.Rejected) != 0 {
			t.Fatalf("%s: editions rejected: %v", name, snapshot.Rejected)
		}
		got := []string{}
		for _, item := range snapshot.Editions.Items {
			got = append(got, item.Language+":"+item.VersionRootRJ)
		}
		if strings.Join(got, ",") != want {
			t.Fatalf("%s: editions %v, want %s", name, got, want)
		}
	}
}

func TestSkippedEditionDoesNotPromoteTheNextWork(t *testing.T) {
	client := scraper.New(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return response(200, `[{"workno":"RJ000001","language_editions":[
			{"workno":"RE308437","lang":null,"display_order":1},
			{"workno":"RJ000001","lang":"JPN","display_order":2}]}]`), nil
	})})
	snapshot, err := client.FetchStatic(t.Context(), "RJ00000001", "ja-jp")
	group := snapshot.Editions
	if err != nil || group == nil || len(group.Items) != 1 || group.Items[0].DisplayOrder != 2 ||
		len(group.Declarations) != 2 || group.Declarations[0].VersionRootRJ != "RE308437" {
		t.Fatalf("edition order lost: %+v, %v", group, err)
	}
}

func TestEditionsWithNoWorkNumberStayAbsentInsteadOfEmptyingStoredOnes(t *testing.T) {
	client := scraper.New(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return response(200, `[{"workno":"RJ000001","product_name":"work","language_editions":`+
			`[{"workno":"RE308437","lang":"ENG","display_order":1}]}]`), nil
	})})
	snapshot, err := client.FetchStatic(t.Context(), "RJ00000001", "ja-jp")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Editions != nil || snapshot.Rejected[works.GroupEditions] == "" {
		t.Fatalf("empty group submitted: %+v rejected=%v", snapshot.Editions, snapshot.Rejected)
	}
}

func TestMalformedEditionRowsRejectTheWholeList(t *testing.T) {
	for _, row := range []string{
		`null`, `{"workno":"RJ000001","lang":null}`, `{"workno":"RJ000001","lang":"　"}`,
		`{"workno":"RJ000001","lang":"JPN","edition_id":{}}`,
	} {
		client := scraper.New(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
			return response(200, `[{"workno":"RJ000001","product_name":"work","language_editions":[`+
				`{"workno":"RJ000002","lang":"CHI_HANS"},`+row+`]}]`), nil
		})})
		snapshot, err := client.FetchStatic(t.Context(), "RJ00000001", "ja-jp")
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Editions != nil || snapshot.Rejected[works.GroupEditions] == "" || snapshot.Core == nil {
			t.Fatalf("row %s: %+v", row, snapshot)
		}
	}
}
