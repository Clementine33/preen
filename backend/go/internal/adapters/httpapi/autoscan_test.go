package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/httpapi"
	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/library/autoscan"
	"github.com/Clementine33/preen/backend/internal/testutil/wirecheck"
)

type wakeRecorder struct {
	ids    []string
	reason string
}

func (w *wakeRecorder) Wake(id string)                      { w.ids = append(w.ids, id) }
func (w *wakeRecorder) Status(string) (bool, string)        { return false, w.reason }
func (*wakeRecorder) Manual(string) ([]string, func(error)) { return nil, nil }

func TestLibraryCatchUpLifecycle(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	changed := make(chan struct{}, 1)
	var scheduler *autoscan.Scheduler
	engine := newTestServer(t, func(d *httpapi.Dependencies, repo *sqlite.Repository) {
		wireInventory(d, repo, nil)
		var err error
		scheduler, err = autoscan.Start(ctx, d.Library, d.Inventory, nil, autoscan.Scope{}, func() {
			select {
			case changed <- struct{}{}:
			default:
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		d.AutoScan = scheduler
		d.Library.OnChange = scheduler.Reload
	})
	root := filepath.Join(t.TempDir(), "music")
	id := createLibraryViaAPI(t, engine, "Music", root)
	path := "/api/v1/libraries/" + id
	check := func(want bool) {
		t.Helper()
		w := doRequest(t, engine, http.MethodGet, path, nil, nil)
		var lib struct {
			Pending *bool `json:"catch_up_pending"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &lib); err != nil || lib.Pending == nil || *lib.Pending != want {
			t.Fatalf("want pending=%t: %s", want, w.Body.String())
		}
	}
	check(true)
	scheduler.Wake(id)
	select {
	case <-changed:
		check(true)
		w := doRequest(t, engine, http.MethodGet, path, nil, nil)
		var lib libraryBody
		if err := json.Unmarshal(
			w.Body.Bytes(),
			&lib,
		); err != nil || lib.LastScanStatus != "failed" {
			t.Fatalf("notification before failure recorded: %s", w.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing automatic scan notification")
	}
	scan := func(body map[string]string, event string) {
		t.Helper()
		w := doRequest(t, engine, http.MethodPost, path+"/scans", body, nil)
		if !strings.Contains(w.Body.String(), "event: "+event) {
			t.Fatal(w.Body.String())
		}
	}
	scan(map[string]string{}, "error")
	check(true)
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	requestCtx, stop := context.WithCancel(ctx)
	stop()
	req := httptest.NewRequestWithContext(requestCtx, http.MethodPost, path+"/scans", strings.NewReader("{}"))
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, req)
	wirecheck.AssertHTTP(
		t,
		req.Method,
		req.URL.Path,
		response.Code,
		map[string]string{},
		response.Body.Bytes(),
		response.Header().Get("Content-Type"),
	)
	if !strings.Contains(response.Body.String(), "event: cancelled") {
		t.Fatal(response.Body.String())
	}
	check(true)
	scan(map[string]string{}, "completed")
	check(false)
	for _, enabled := range []bool{false, true} {
		w := doRequest(t, engine, http.MethodPatch, path, map[string]bool{"auto_scan": enabled}, nil)
		if w.Code != http.StatusOK {
			t.Fatal(w.Body.String())
		}
		check(enabled)
	}
	scan(map[string]string{"mode": "full"}, "completed")
	check(false)
	other := createLibraryViaAPI(t, engine, "Other", t.TempDir())
	if pending, _ := scheduler.Status(other); !pending {
		t.Fatal("new library should be pending")
	}
	w := doRequest(t, engine, http.MethodDelete, "/api/v1/libraries/"+other, nil, nil)
	if pending, _ := scheduler.Status(other); w.Code != http.StatusNoContent || pending {
		t.Fatalf("delete: %s", w.Body.String())
	}
}

func TestLibraryWatchReason(t *testing.T) {
	w := &wakeRecorder{reason: "watch_limit"}
	engine := newTestServer(t, func(d *httpapi.Dependencies, _ *sqlite.Repository) { d.AutoScan = w })
	id := createLibraryViaAPI(t, engine, "Music", t.TempDir())
	path := "/api/v1/libraries"
	for _, url := range []string{path, path + "/" + id} {
		response := doRequest(t, engine, http.MethodGet, url, nil, nil)
		if !strings.Contains(response.Body.String(), `"watch_error":"watch_limit"`) {
			t.Fatal(response.Body.String())
		}
	}
	response := doRequest(t, engine, http.MethodPatch, path+"/"+id, map[string]bool{"auto_scan": false}, nil)
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "watch_error") {
		t.Fatal(response.Body.String())
	}
}
