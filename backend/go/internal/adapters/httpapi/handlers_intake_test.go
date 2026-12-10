package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/httpapi"
	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/intake"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/testutil/wirecheck"
)

// intakeBody decodes every intake response the routes answer with.
type intakeBody struct {
	Code      string `json:"code"`
	Pending   int    `json:"pending"`
	Attention int    `json:"attention"`
	Ignored   int    `json:"ignored"`
	Items     []struct {
		RelPath    string  `json:"rel_path"`
		Step       *string `json:"step"`
		ReasonCode *string `json:"reason_code"`
	} `json:"items"`
}

// intakeFixture seeds two attention rows (the first with a step and reason) and
// one pending row, and returns a caller for the routes plus the ledger base path.
func intakeFixture(t *testing.T) (call func(method, target string) (int, intakeBody), base string) {
	t.Helper()
	repo, err := sqlite.NewRepository(filepath.Join(t.TempDir(), "intake.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	handler := wirecheck.Handler(
		t,
		httpapi.NewServer(httpapi.Dependencies{Library: library.NewService(repo, nil, repo, nil)}),
	)
	lib, err := repo.CreateLibrary("Music", "/music")
	if err != nil {
		t.Fatal(err)
	}
	db := repo.DB()
	if _, err = db.Exec(`INSERT INTO works (id, collected_at, updated_at) VALUES
		('RJ00000001', '2026-01-01T00:00:00.000000000Z', '2026-01-01T00:00:00.000000000Z'),
		('RJ00000002', '2026-01-01T00:00:00.000000000Z', '2026-01-01T00:00:00.000000000Z'),
		('RJ00000003', '2026-01-01T00:00:00.000000000Z', '2026-01-01T00:00:00.000000000Z')`); err != nil {
		t.Fatal(err)
	}
	for i, state := range []string{"attention", "attention", "pending"} {
		id := string(rune('a' + i))
		if _, err = db.Exec(
			`INSERT INTO work_copies (id, work_id, library_id, rel_path, created_at) VALUES (?, ?, ?, ?, '2026-01-01T00:00:00.000000000Z')`,
			id,
			"RJ0000000"+string(rune('1'+i)),
			lib.ID,
			"dir "+id,
		); err != nil {
			t.Fatal(err)
		}
		step, reason := any(nil), any(nil)
		if i == 0 {
			step, reason = "metadata_refresh", "NO_CORE"
		}
		if _, err = db.Exec(
			`INSERT INTO intake_ledger (copy_id, library_id, state, step, reason_code, updated_at) VALUES (?, ?, ?, ?, ?, '2026-01-01T00:00:00.000000000Z')`,
			id,
			lib.ID,
			state,
			step,
			reason,
		); err != nil {
			t.Fatal(err)
		}
	}
	call = func(method, target string) (int, intakeBody) {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, target, nil))
		var out intakeBody
		if w.Body.Len() > 0 {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code, out
	}
	return call, "/api/v1/libraries/" + lib.ID + "/intake"
}

func TestIntakeLedgerReadPages(t *testing.T) {
	call, base := intakeFixture(t)

	code, out := call(http.MethodGet, base+"?limit=1&page=2")
	if code != 200 || out.Pending != 1 || out.Attention != 2 || len(out.Items) != 1 {
		t.Fatalf("page 2 = %d %+v", code, out)
	}
	if it := out.Items[0]; it.RelPath != "dir b" || it.Step != nil || it.ReasonCode != nil {
		t.Fatalf("item = %+v", it)
	}
	code, out = call(http.MethodGet, base+"?limit=2")
	if it := out.Items[0]; code != 200 || len(out.Items) != 2 || it.Step == nil || *it.Step != "metadata_refresh" ||
		it.ReasonCode == nil || *it.ReasonCode != "NO_CORE" {
		t.Fatalf("page 1 = %d %+v", code, out)
	}
	for _, q := range []string{"?page=0", "?limit=0", "?limit=201", "?page=abc"} {
		if code, out = call(http.MethodGet, base+q); code != 400 || out.Code != "INVALID_PAGE" {
			t.Fatalf("%s = %d %+v", q, code, out)
		}
	}
	if code, out = call(http.MethodGet, "/api/v1/libraries/missing/intake"); code != 404 ||
		out.Code != "LIBRARY_NOT_FOUND" {
		t.Fatalf("missing library = %d %+v", code, out)
	}
}

func TestIntakeLedgerIgnore(t *testing.T) {
	call, base := intakeFixture(t)

	// Ignoring one copy is idempotent.
	for range 2 {
		if code, _ := call(http.MethodDelete, base+"/copies/a"); code != 204 {
			t.Fatalf("ignore one = %d", code)
		}
	}
	if code, out := call(http.MethodDelete, "/api/v1/libraries/missing/intake/copies/a"); code != 404 {
		t.Fatalf("ignore in missing library = %d %+v", code, out)
	}
	for _, q := range []string{"", "?state=done", "?state="} {
		if code, out := call(http.MethodDelete, base+"/copies"+q); code != 400 || out.Code != "INVALID_ARGUMENT" {
			t.Fatalf("bulk %q = %d %+v", q, code, out)
		}
	}
	if code, out := call(http.MethodDelete, base+"/copies?state=attention"); code != 200 || out.Ignored != 1 {
		t.Fatalf("ignore attention = %d %+v", code, out)
	}
	if code, out := call(http.MethodDelete, base+"/copies?state=pending"); code != 200 || out.Ignored != 1 {
		t.Fatalf("ignore pending = %d %+v", code, out)
	}
	if code, out := call(http.MethodGet, base); code != 200 || out.Pending != 0 || out.Attention != 0 ||
		len(out.Items) != 0 {
		t.Fatalf("empty = %d %+v", code, out)
	}
}

type stubRuns struct{ run *intake.Run }

func (stubRuns) Dispatch(string)                       {}
func (s stubRuns) LastRun(string) (*intake.Run, error) { return s.run, nil }

func TestIntakeLedgerReadCarriesTheLatestRun(t *testing.T) {
	repo, err := sqlite.NewRepository(filepath.Join(t.TempDir(), "intake.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	lib, err := repo.CreateLibrary("Music", "/music")
	if err != nil {
		t.Fatal(err)
	}
	started := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	read := func(runs httpapi.IntakeRuns) map[string]any {
		handler := wirecheck.Handler(t, httpapi.NewServer(httpapi.Dependencies{
			Library: library.NewService(repo, nil, repo, nil), Intake: runs,
		}))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/libraries/"+lib.ID+"/intake", nil))
		var out map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("read = %d %s", w.Code, w.Body.String())
		}
		return out
	}
	if out := read(stubRuns{}); out["run"] != nil {
		t.Fatalf("a library with no run reads run = %v", out["run"])
	}
	run, _ := read(stubRuns{&intake.Run{
		Result: intake.ResultRunning, WorksetID: "ws-1", Step: "metadata_refresh", Phase: intake.PhaseExecuting,
		Done: 2, Total: 5, StartedAt: started,
	}})["run"].(map[string]any)
	if run["result"] != "running" || run["step"] != "metadata_refresh" || run["phase"] != "executing" ||
		run["done"] != 2.0 || run["total"] != 5.0 || run["workset_id"] != "ws-1" || run["reason_code"] != nil ||
		run["finished_at"] != nil {
		t.Fatalf("run = %v", run)
	}
}
