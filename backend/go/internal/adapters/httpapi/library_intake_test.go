package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/httpapi"
	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/testutil/wirecheck"
)

func TestLibraryIntakeSwitchesThroughAPI(t *testing.T) {
	repo, err := sqlite.NewRepository(filepath.Join(t.TempDir(), "intake.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	handler := wirecheck.Handler(
		t,
		httpapi.NewServer(httpapi.Dependencies{Library: library.NewService(repo, nil, repo, nil)}),
	)
	patch := func(id, body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/libraries/"+id, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(w, req)
		var out map[string]any
		if unmarshalErr := json.Unmarshal(w.Body.Bytes(), &out); unmarshalErr != nil {
			t.Fatal(unmarshalErr)
		}
		return w.Code, out
	}
	lib, err := repo.CreateLibrary("Music", "/music")
	if err != nil {
		t.Fatal(err)
	}
	if lib.Intake.MetadataRefresh || lib.Intake.Rename {
		t.Fatalf("new library intake = %+v", lib.Intake)
	}

	// Refused before a successful scan; the same request's rename is not applied either.
	code, out := patch(lib.ID, `{"name":"renamed","intake_rename":true}`)
	if code != 409 || out["code"] != "INTAKE_REQUIRES_SUCCESSFUL_SCAN" {
		t.Fatalf("refusal = %d %v", code, out)
	}
	if got, _ := repo.GetLibrary(lib.ID); got.Name != "Music" || got.Intake.Rename {
		t.Fatalf("refused patch changed the library: %+v", got)
	}

	if err = repo.UpdateLibraryScanState(lib.ID, library.ScanCompleted, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	code, out = patch(lib.ID, `{"intake_rename":true}`)
	if code != 200 || out["intake_rename"] != true || out["intake_metadata_refresh"] != false ||
		out["intake_enabled_at"] == nil {
		t.Fatalf("enable = %d %v", code, out)
	}
	code, out = patch(lib.ID, `{"intake_rename":false}`)
	if code != 200 || out["intake_rename"] != false || out["intake_enabled_at"] != nil {
		t.Fatalf("disable = %d %v", code, out)
	}
}
