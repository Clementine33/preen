package httpapi_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/httpapi"
	"github.com/Clementine33/preen/backend/internal/adapters/scraper"
	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

// upstreamFunc answers the scraper's requests with a status and a JSON body.
type upstreamFunc func(*http.Request) (int, string)

func (f upstreamFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f(r)
	return &http.Response{
		StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r,
	}, nil
}

func previewServer(t *testing.T, upstream upstreamFunc) (http.Handler, *scraper.Client) {
	t.Helper()
	client := scraper.New(&http.Client{Transport: upstream})
	return newTestServer(t, func(d *httpapi.Dependencies, repo *sqlite.Repository) {
		d.Previews = refresh.NewPreviewer(repo, client.WithoutThrottleWait())
	}), client
}

func getPreview(t *testing.T, server http.Handler, rj string) *httptest.ResponseRecorder {
	t.Helper()
	return doRequest(t, server, http.MethodGet, "/api/v1/dlsite/"+rj, nil, nil)
}

func TestSourcePreviewBody(t *testing.T) {
	server, _ := previewServer(t, func(r *http.Request) (int, string) {
		if strings.HasSuffix(r.URL.Path, "/ajax") {
			return http.StatusOK, `{"RJ000002":{"dl_count":1}}`
		}
		return http.StatusOK, `[{"workno":"RJ000001","product_name":"作品","maker_name":"circle",
			"regist_date":"2025-03-01 00:00:00","image_main":{"url":"//img.dlsite.jp/a.jpg"},
			"genres":[{"id":1,"name":"tag"}],"creaters":[],"translation_info":{"is_original":true},
			"language_editions":[{"workno":"RJ000002","lang":"CHI_HANS","label":"简体中文","display_order":2}]}]`
	})
	source := func(rj string) string {
		return `"source_url":"https://www.dlsite.com/maniax/work/=/product_id/` + rj + `.html"`
	}
	want := `{"rj":"RJ00000001","title":"作品","title_language":"JPN","circle":"circle",` +
		`"language":null,"release_date":"2025-03-01",` +
		`"cover_url":"https://img.dlsite.jp/a.jpg","voice_actors":[],"source_tags":[{"name":"tag"}],` +
		`"relation":{"role":"original","language":null,"original_rj":null,"parent_rj":null},"edition_tree":[` +
		`{"language":"JPN","label":null,"held":false,"root":{"rj":"RJ00000001","role":"original","is_work":false,` +
		`"held":false,"language":null,"relation":{"role":"original","language":null,"original_rj":null,` +
		`"parent_rj":null},` + source("RJ000001") + `},"translations":[]},` +
		`{"language":"CHI_HANS","label":"简体中文","held":false,"root":{"rj":"RJ00000002","role":"edition_page",` +
		`"is_work":false,"held":false,"language":"CHI_HANS","relation":{"role":null,"language":null,` +
		`"original_rj":null,"parent_rj":null},` + source("RJ000002") + `},"translations":[]}]}`
	for _, rj := range []string{"rj000001", "RJ00000001"} {
		if w := getPreview(t, server, rj); w.Code != http.StatusOK || w.Body.String() != want {
			t.Fatalf("%s = %d %s\nwant %s", rj, w.Code, w.Body.String(), want)
		}
	}
}

func TestSourcePreviewErrors(t *testing.T) {
	for _, tc := range []struct {
		name, rj, body string
		upstream       int
		status         int
		code           string
	}{
		{"invalid number", "RJ1234567", `[]`, http.StatusOK, http.StatusBadRequest, "INVALID_ARGUMENT"},
		{"no such number", "RJ000001", `[]`, http.StatusOK, http.StatusNotFound, "SOURCE_WORK_NOT_FOUND"},
		{"null answer", "RJ000001", `null`, http.StatusOK, http.StatusServiceUnavailable, "SOURCE_UNAVAILABLE"},
		{"no title", "RJ000001", `[{"workno":"RJ000001"}]`, http.StatusOK, http.StatusServiceUnavailable, "SOURCE_UNAVAILABLE"},
		{"blocked", "RJ000001", ``, http.StatusForbidden, http.StatusServiceUnavailable, "SOURCE_UNAVAILABLE"},
		{"rate limited", "RJ000001", ``, http.StatusTooManyRequests, http.StatusServiceUnavailable, "SOURCE_UNAVAILABLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, _ := previewServer(t, func(*http.Request) (int, string) { return tc.upstream, tc.body })
			w := getPreview(t, server, tc.rj)
			if code, _ := errorEnvelope(t, w); w.Code != tc.status || code != tc.code {
				t.Fatalf("response = %d %s", w.Code, w.Body.String())
			}
		})
	}
}

// TestSourcePreviewSharesTheThrottleWindow: a 429 a preview receives closes the
// source for refreshes too, and later previews fail without a request.
func TestSourcePreviewSharesTheThrottleWindow(t *testing.T) {
	calls := 0
	server, client := previewServer(t, func(*http.Request) (int, string) {
		calls++
		return http.StatusTooManyRequests, ``
	})
	start := time.Now()
	for range 2 {
		if w := getPreview(t, server, "RJ000001"); w.Code != http.StatusServiceUnavailable {
			t.Fatalf("response = %d %s", w.Code, w.Body.String())
		}
	}
	if calls != 1 || time.Since(start) > 2*time.Second {
		t.Fatalf("%d requests in %s, want 1 at once", calls, time.Since(start))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := client.FetchStatic(ctx, works.WorkCode("RJ00000001"), "ja-jp"); err == nil || calls != 1 {
		t.Fatalf("refresh client ignored the window: %d requests, %v", calls, err)
	}
}
