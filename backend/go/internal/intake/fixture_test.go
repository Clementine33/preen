package intake_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/coverhttp"
	"github.com/Clementine33/preen/backend/internal/adapters/filesystem"
	"github.com/Clementine33/preen/backend/internal/adapters/scraper"
	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/dirrename"
	"github.com/Clementine33/preen/backend/internal/intake"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/coverdelivery"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
	"github.com/Clementine33/preen/backend/internal/workset"
)

// fixture is a library with scanned work directories, the real metadata Task
// over a fake scraper server, and the intake service over both.
type fixture struct {
	t        *testing.T
	repo     *sqlite.Repository
	gate     *admission.Gate
	root     string
	libID    string
	copies   map[string]string // directory name -> copy id
	worksets workset.Service
	covers   *coverdelivery.Service
	intake   *intake.Service
	// dispatched is when the last dispatch through the fixture began; await
	// only accepts a summary of a run that started after it.
	dispatched time.Time
}

type transport struct{ server *httptest.Server }

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.URL.Scheme, clone.URL.Host = "http", t.server.Listener.Addr().String()
	return t.server.Client().Transport.RoundTrip(clone)
}

// newFixture scans one directory per name (each a work of that code), turns
// the metadata switch on and enrolls every directory in the ledger as pending.
// wrap lets a test intercept the Workset service the run drives.
func newFixture(
	t *testing.T, names []string, batch workset.BatchExecutor, wrap func(workset.Service) intake.Worksets,
) *fixture {
	t.Helper()
	repo, err := sqlite.NewDevelopmentRepository(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	root := t.TempDir()
	lib, err := repo.CreateLibrary("test", root)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err = os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pipeline := inventory.NewPipeline(
		sqlite.NewScanStaging(repo), filesystem.WalkRootEntriesParallel, filesystem.WalkFolderEntries, nil,
	)
	if _, err = pipeline.ScanRootCtx(t.Context(), root, inventory.WithLibrary(lib.ID)); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/maniax/api/=/product.json" {
			_, _ = w.Write([]byte(`[{"workno":"RJ000001","product_name":"fresh","genres":[],"creaters":{},` +
				`"language_editions":[],"image_main":{"url":"//img.dlsite.jp/main.webp"}}]`))
			return
		}
		_, _ = w.Write([]byte(`{"RJ000001":{"dl_count":1,"translation_info":{"is_original":true}}}`))
	}))
	t.Cleanup(server.Close)
	source := scraper.New(&http.Client{Transport: transport{server}})
	gate := admission.NewGate(repo.HasActiveSession)
	covers, err := coverdelivery.New(coverdelivery.Dependencies{
		Store:      repo,
		Downloader: coverhttp.New(nil),
		Source:     source,
		Files:      filesystem.CoverFiles{},
		Acquire:    gate.BeginManual,
	})
	if err != nil {
		t.Fatal(err)
	}
	run := refresh.Executor{
		Metadata: refresh.NewService(works.NewService(repo, nil, nil, nil, ""), repo, source, source),
		Covers:   covers,
	}.Run
	if batch != nil {
		run = batch
	}
	renameTask := dirrename.New(repo, filesystem.ReadRenameDirectory, dirrename.ExecutionIO{
		ResolveDirectory: filesystem.ResolveMember,
		Rename:           filesystem.RenameNoReplace,
		Relocate:         repo.RelocateDirectory,
		PendingCovers:    repo.HasPendingRenameCovers,
	})
	svc := workset.NewService(repo, 1, 1,
		[]workset.Task{refresh.NewTask(repo, filesystem.CheckWorkDirectory), renameTask},
		func(context.Context, string, string) error { return nil }, gate.Enqueue,
		map[string]workset.BatchExecutor{refresh.Kind: run})
	svc.DispatcherHandle().Start()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = svc.DispatcherHandle().Stop(ctx)
	})
	f := &fixture{
		t:        t,
		repo:     repo,
		gate:     gate,
		root:     root,
		libID:    lib.ID,
		copies:   map[string]string{},
		worksets: svc,
		covers:   covers,
	}
	f.enableIntake()
	for _, name := range names {
		var id string
		if err = repo.DB().QueryRow("SELECT id FROM work_copies WHERE library_id = ? AND rel_path = ?", lib.ID, name).
			Scan(&id); err != nil {
			t.Fatalf("copy of %s: %v", name, err)
		}
		f.copies[name] = id
		f.enroll(id)
	}
	var w intake.Worksets = svc
	if wrap != nil {
		w = wrap(svc)
	}
	f.intake = intake.NewService(t.Context(), repo, w)
	f.intake.SetPoll(5 * time.Millisecond)
	return f
}

func (f *fixture) enableIntake() {
	f.t.Helper()
	if err := f.repo.UpdateLibraryScanState(f.libID, library.ScanCompleted, "", time.Now()); err != nil {
		f.t.Fatal(err)
	}
	f.setIntake(true, false)
}

// setIntake sets both intake switches.
func (f *fixture) setIntake(metadata, rename bool) {
	f.t.Helper()
	if _, err := library.NewService(f.repo, nil, f.repo, nil).
		Patch(f.libID, library.PatchRequest{MetadataRefresh: &metadata, Rename: &rename}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) enroll(copyID string) {
	f.t.Helper()
	if _, err := f.repo.DB().Exec(
		"INSERT INTO intake_ledger (copy_id, library_id, state, updated_at) VALUES (?, ?, 'pending', '2026-01-01T00:00:00Z')",
		copyID, f.libID,
	); err != nil {
		f.t.Fatal(err)
	}
}

// row is a ledger row as the tests compare it; ok is false when it is gone.
type row struct {
	state, step, reason string
	ok                  bool
}

func (f *fixture) row(name string) row {
	f.t.Helper()
	var r row
	err := f.repo.DB().QueryRow(
		"SELECT state, COALESCE(step,''), COALESCE(reason_code,'') FROM intake_ledger WHERE copy_id = ?", f.copies[name],
	).
		Scan(&r.state, &r.step, &r.reason)
	r.ok = err == nil
	return r
}

func (f *fixture) enableCoverDownload() {
	f.t.Helper()
	current, err := f.worksets.GetTaskSettings(f.t.Context(), refresh.Kind)
	if err != nil {
		f.t.Fatal(err)
	}
	payload := `{"mode":"fill_missing","locale":"ja-jp","download_cover":true}`
	if _, err = f.worksets.SaveTaskSettings(f.t.Context(), refresh.Kind, []byte(payload), current.ETag); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) currentWorksetID() string {
	f.t.Helper()
	view, err := f.worksets.GetCurrentWorkset(f.t.Context(), f.libID, refresh.Kind)
	if err != nil {
		f.t.Fatal(err)
	}
	if view == nil {
		return ""
	}
	return view.WorksetID
}

// userReplaces stands for the user creating a Workset over all scanned
// directories, expecting the record the caller names as current.
func userReplaces(t *testing.T, svc workset.Service, libID, expected string) {
	t.Helper()
	if _, err := svc.CreateCurrentWorkset(t.Context(), workset.CreateCurrentRequest{
		LibraryID:         libID,
		OperationType:     refresh.Kind,
		Selection:         workset.Selection{All: true},
		ExpectedCurrentID: expected,
	}); err != nil {
		t.Fatal(err)
	}
}

// dispatch starts a run and remembers when, so await cannot be satisfied by the
// summary of an earlier run.
func (f *fixture) dispatch() {
	f.t.Helper()
	f.dispatched = time.Now()
	f.intake.Dispatch(f.libID)
}

// run dispatches a run and returns the summary it ends with.
func (f *fixture) run() *intake.Run {
	f.t.Helper()
	f.dispatch()
	return f.await()
}

// await waits until the summary of a run started by the last dispatch is no
// longer running.
func (f *fixture) await() *intake.Run {
	f.t.Helper()
	var saved *intake.Run
	for range 1000 {
		var err error
		if saved, err = f.intake.LastRun(f.libID); err != nil {
			f.t.Fatal(err)
		}
		if saved != nil && saved.Result != intake.ResultRunning && !saved.StartedAt.Before(f.dispatched) {
			return saved
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.t.Fatalf("the run did not end: %+v", saved)
	return nil
}
