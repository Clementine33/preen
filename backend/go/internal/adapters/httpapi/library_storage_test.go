package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Clementine33/preen/backend/internal/testutil/wirecheck"

	"github.com/Clementine33/preen/backend/internal/adapters/httpapi"
	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/library"
)

type storageAPIResponse struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	RootPath     string               `json:"root_path"`
	StorageClass string               `json:"storage_class"`
	Remote       *bool                `json:"remote"`
	AutoScan     *bool                `json:"auto_scan"`
	Libraries    []storageAPIResponse `json:"libraries"`
}

// libraryAPI serves the library routes over a release database at path and
// returns a request helper that checks the status and decodes the body.
func libraryAPI(t *testing.T, path string) (
	*sqlite.Repository,
	func(method, route, body string, status int) storageAPIResponse,
) {
	t.Helper()
	repo, err := sqlite.NewRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	handler := wirecheck.Handler(
		t,
		httpapi.NewServer(httpapi.Dependencies{Library: library.NewService(repo, nil, repo, nil)}),
	)
	return repo, func(method, route, body string, status int) storageAPIResponse {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1"+route, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: status %d, want %d: %s", method, route, w.Code, status, w.Body)
		}
		var out storageAPIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
}

func TestLibraryStorageClassPersistsThroughAPI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.db")
	repo, request := libraryAPI(t, path)
	created := request("POST", "/libraries", `{"name":"music","root_path":"/music"}`, 201)
	if created.StorageClass != "hdd" {
		t.Fatalf("new library storage class = %v, want hdd", created.StorageClass)
	}
	route := "/libraries/" + created.ID
	updated := request("PATCH", route, `{"storage_class":"ssd"}`, 200)
	if updated.StorageClass != "ssd" {
		t.Fatalf("updated library = %v", updated)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	repo, request = libraryAPI(t, path)
	defer repo.Close()
	renamed := request("PATCH", route, `{"name":"renamed"}`, 200)
	if renamed.Name != "renamed" || renamed.StorageClass != "ssd" {
		t.Fatalf("rename lost storage class: %v", renamed)
	}
	got := request("GET", route, "", 200)
	if got.StorageClass != "ssd" {
		t.Fatalf("reopened library = %v", got)
	}
	listed := request("GET", "/libraries", "", 200)
	if listed.Libraries[0].StorageClass != "ssd" {
		t.Fatalf("list = %v", listed)
	}
	for _, invalid := range []string{`"nvme"`, `""`, `1`, `null`} {
		request("PATCH", route, `{"storage_class":`+invalid+`}`, 400)
	}
	got = request("GET", route, "", 200)
	if got.StorageClass != "ssd" {
		t.Fatalf("invalid patch changed storage: %v", got)
	}
	reverted := request("PATCH", route, `{"storage_class":"hdd"}`, 200)
	if reverted.StorageClass != "hdd" {
		t.Fatalf("reverted library = %v", reverted)
	}
}

func TestLibraryRemoteAndAutoScanPatch(t *testing.T) {
	repo, request := libraryAPI(t, filepath.Join(t.TempDir(), "library.db"))
	defer repo.Close()
	settings := func(lib storageAPIResponse) [2]bool {
		t.Helper()
		if lib.Remote == nil || lib.AutoScan == nil {
			t.Fatalf("response lacks remote or auto_scan: %+v", lib)
		}
		return [2]bool{*lib.Remote, *lib.AutoScan}
	}
	created := request("POST", "/libraries", `{"name":"music","root_path":"/music"}`, 201)
	if got := settings(created); got != ([2]bool{}) {
		t.Fatalf("new library remote, auto_scan = %v", got)
	}
	route := "/libraries/" + created.ID
	for _, step := range []struct {
		body string
		want [2]bool
	}{
		{`{"remote":true}`, [2]bool{true, false}},
		{`{"auto_scan":true}`, [2]bool{true, true}},
		{`{"name":"renamed"}`, [2]bool{true, true}},
		{`{"auto_scan":false}`, [2]bool{true, false}},
		{`{"remote":false,"auto_scan":true}`, [2]bool{false, true}},
	} {
		if got := settings(request("PATCH", route, step.body, 200)); got != step.want {
			t.Fatalf("PATCH %s: remote, auto_scan = %v, want %v", step.body, got, step.want)
		}
	}
	for _, field := range []string{"remote", "auto_scan"} {
		for _, invalid := range []string{`null`, `1`, `0`, `"true"`} {
			request("PATCH", route, `{"`+field+`":`+invalid+`}`, 400)
		}
	}
	request("PATCH", route, `{"remote":true}`, 200)
	single := settings(request("GET", route, "", 200))
	listed := settings(request("GET", "/libraries", "", 200).Libraries[0])
	if single != [2]bool{true, true} || listed != single {
		t.Fatalf("single = %v, listed = %v", single, listed)
	}
}
