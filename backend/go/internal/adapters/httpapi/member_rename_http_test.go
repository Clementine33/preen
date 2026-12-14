package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/Clementine33/preen/backend/internal/adapters/filesystem"
	"github.com/Clementine33/preen/backend/internal/adapters/httpapi"
	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/fileops"
	"github.com/Clementine33/preen/backend/internal/library"
)

// TestRenameMemberFolder renames the member directory through the API: the
// disk moves, the answer names the new dir_id, and a name without exactly one
// work code is refused before anything is touched.
func TestRenameMemberFolder(t *testing.T) {
	wakes := &wakeRecorder{}
	var repo *sqlite.Repository
	engine := newTestServer(t, func(d *httpapi.Dependencies, fixture *sqlite.Repository) {
		d.AutoScan = wakes
		repo = fixture
		gate := admission.NewGate(fixture.HasActiveSession)
		testGate(d, fixture, gate)
		d.FileOps = fileops.NewService(
			gate,
			func(context.Context, string, string) error { return nil },
			filesystem.Recover,
			filesystem.RenameNoReplace, filesystem.IsResolvedWithinRoot, fixture.MoveInventoryPath,
		).WithMemberRename(fixture.RelocateDirectoryAs, fixture.HasPendingRenameCovers)
	})
	libID, root := treeLibrary(t, engine, repo, "Music")
	seedDir(t, repo, root, "RJ000001 old")
	dirID := dirIDFor(t, engine, libID, "RJ000001 old")
	path := fmt.Sprintf("/api/v1/libraries/%s/tree/rename?dir=%s", libID, dirID)

	refused := doRequest(t, engine, http.MethodPost, path, map[string]any{"name": "no code"}, nil)
	if code, _ := errorEnvelope(t, refused); refused.Code != http.StatusBadRequest || code != "NAME_CODE_INVALID" {
		t.Fatalf("codeless name = %d %s", refused.Code, refused.Body.String())
	}

	w := doRequest(t, engine, http.MethodPost, path, map[string]any{"name": "RJ000001 new"}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("rename = %d %s", w.Code, w.Body.String())
	}
	if len(wakes.ids) != 1 || wakes.ids[0] != libID {
		t.Fatalf("rename wakes = %v", wakes.ids)
	}
	var out struct {
		DirID      string `json:"dir_id"`
		MemberPath string `json:"member_path"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.MemberPath != "RJ000001 new" || out.DirID != library.DirID(libID, filepath.ToSlash(root), "RJ000001 new") {
		t.Fatalf("answer = %+v", out)
	}
	if _, err := os.Stat(filepath.Join(root, "RJ000001 new")); err != nil {
		t.Fatal(err)
	}
	if got := dirIDFor(t, engine, libID, "RJ000001 new"); got != out.DirID {
		t.Fatalf("listed dir_id = %q, answered %q", got, out.DirID)
	}
}
