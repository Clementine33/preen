// Package app is the assembly root. It is the one place that knows every
// adapter at once — the repository, the filesystem walker, the encoder, the
// settings file and the HTTP transport — and it owns the process's lifetime:
// startup recovery, the background loops, the listener and the shutdown order.
// Nothing below it depends on it.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/coverhttp"
	"github.com/Clementine33/preen/backend/internal/adapters/diaglog"
	"github.com/Clementine33/preen/backend/internal/adapters/ffmpeg"
	"github.com/Clementine33/preen/backend/internal/adapters/filesystem"
	"github.com/Clementine33/preen/backend/internal/adapters/githubrelease"
	"github.com/Clementine33/preen/backend/internal/adapters/httpapi"
	"github.com/Clementine33/preen/backend/internal/adapters/media"
	"github.com/Clementine33/preen/backend/internal/adapters/scraper"
	appconfig "github.com/Clementine33/preen/backend/internal/adapters/settings"
	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/adapters/sysproxy"
	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/cleanup"
	"github.com/Clementine33/preen/backend/internal/collections"
	"github.com/Clementine33/preen/backend/internal/conversion"
	"github.com/Clementine33/preen/backend/internal/conversion/execute"
	"github.com/Clementine33/preen/backend/internal/fileops"
	"github.com/Clementine33/preen/backend/internal/intake"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/library/autoscan"
	"github.com/Clementine33/preen/backend/internal/library/scan"
	"github.com/Clementine33/preen/backend/internal/notify"
	"github.com/Clementine33/preen/backend/internal/works/coverdelivery"
	"github.com/Clementine33/preen/backend/internal/works/refresh"

	"github.com/Clementine33/preen/backend/internal/dirrename"
	"github.com/Clementine33/preen/backend/internal/thumbnail"
	"github.com/Clementine33/preen/backend/internal/updatecheck"
	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/workset"
)

// Run starts the process: it opens the repository, assembles the services,
// serves until ctx is done, and returns once everything it started has stopped.
// Startup failures are fatal so CI and dev surface them.
func Run(ctx context.Context, cfg Config) {
	// Everything the process says goes to stdout as logfmt, next to the
	// handshake line, and its recent tail stays in memory for Log Export.
	logger, logTail, err := diaglog.New(os.Stdout, cfg.LogLevel)
	if err != nil {
		fatal("log configuration", err)
	}
	slog.SetDefault(logger)
	if err = appconfig.SeedDefaults(cfg.ConfigDir); err != nil {
		fatal("initial configuration", err)
	}
	server, err := appconfig.NewReader(cfg.ConfigDir).Server(cfg.Token, cfg.AllowLAN, cfg.Port)
	if err != nil {
		fatal("server configuration", err)
	}
	var webRoot *os.Root
	if cfg.WebDir != "" {
		webRoot, err = os.OpenRoot(cfg.WebDir)
		if err != nil {
			fatal("web directory", err)
		}
		defer webRoot.Close()
		index, openErr := webRoot.Open("index.html")
		if openErr != nil {
			fatal("web directory index.html", openErr)
		}
		info, statErr := index.Stat()
		_ = index.Close()
		if statErr != nil || !info.Mode().IsRegular() {
			fatal("web directory must contain a readable index.html file", statErr)
		}
	}
	dbPath := filepath.Join(cfg.DataDir, "cache.db")
	if ensureErr := sqlite.EnsureDBPath(dbPath); ensureErr != nil {
		fatal("ensure db path", ensureErr)
	}

	if tempErr := sqlite.SetTempDirectory(cfg.DataDir); tempErr != nil {
		fatal("sqlite temp directory", tempErr)
	}

	// A crash can leave capability-check scratch files behind; nothing in tmp
	// outlives its process.
	if rmErr := os.RemoveAll(filepath.Join(cfg.DataDir, "tmp")); rmErr != nil {
		slog.Warn("clear scratch directory", "err", rmErr)
	}

	openRepository := sqlite.NewRepository
	if IsDevelopmentVersion(cfg.Version) {
		openRepository = sqlite.NewDevelopmentRepository
	}
	repo, err := openRepository(dbPath)
	if err != nil {
		fatal("open repository", err)
	}

	// Whether this database can give freed space back is worth one line at
	// startup: the answer is fixed when the file is created, and reclamation
	// cannot change it later (ADR 0001).
	logAutoVacuumMode(ctx, repo)

	runServer(ctx, repo, cfg, server, webRoot, logTail)
}

// started is when this process began, as Log Export reports it.
var started = time.Now()

// fatal ends a startup that cannot continue; deferred cleanup is skipped, as
// nothing it would release has been handed out yet.
func fatal(msg string, err error) {
	slog.Error(msg, "err", err)
	os.Exit(1)
}

// Config is what the process is started with: where its data and configuration
// live, the build's version, and optional listener, token and web overrides.
type Config struct {
	DataDir   string
	ConfigDir string
	Token     string
	Version   string
	// LogLevel is PREEN_LOG_LEVEL; empty means info.
	LogLevel string
	AllowLAN *bool
	Port     *int
	WebDir   string
}

// ParseCORSOrigins splits a comma-separated allowlist into a slice, trimming
// whitespace and dropping empty segments. An empty input disables cross-origin access.
func ParseCORSOrigins(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// retentionWindows are how long the idle-time maintenance pass keeps finished
// session records: scans are disposable once their inventory has been merged,
// while a planning session is the record of a generation key and has to outlive
// the idempotency-key guarantee the workset service makes (ADR 0001).
const (
	scanRetention       = 7 * 24 * time.Hour
	generationRetention = 30 * 24 * time.Hour
)

// logAutoVacuumMode says once whether this database can return freed pages to
// the filesystem at all. A file created before incremental auto-vacuum existed
// keeps them: the mode is fixed when the file is created, and reclamation
// cannot turn it on, so the operator has to point PREEN_DATA_DIR somewhere new.
func logAutoVacuumMode(ctx context.Context, repo *sqlite.Repository) {
	mode, err := repo.AutoVacuumMode(ctx)
	if err != nil {
		slog.Error("auto_vacuum probe failed", "err", err)
		return
	}
	if mode != sqlite.AutoVacuumIncremental {
		slog.Warn("database cannot return freed pages", "auto_vacuum", mode,
			"hint", "point PREEN_DATA_DIR at a new directory for a database that can")
	}
}

// services is the wired core: one gate, one scanning entry, one library entry
// and the workset service. It exists so the listener setup below reads as
// startup, not as assembly.
type services struct {
	gate    *admission.Gate
	library *library.Service
	scan    inventory.Service
	fileOps *fileops.Service
	workset workset.Service
	// catalog owns the classifier tag library the settings pages edit.
	catalog *conversion.Catalog
	// works is the logical work catalog the library's directories bind to.
	works *works.Service
	// mediaFacts measures the inventory's unknown media facts in the
	// background, after scans and exact file synchronization (ADR 0013).
	mediaFacts *inventory.MediaEnricher
	// worksChanged tells the root stream's readers that committed catalog
	// changes (metadata, inventory, bindings) may alter what they list.
	worksChanged *notify.Hub
	// Metadata execution belongs to worksets; cover delivery owns its background queue.
	metadata *refresh.Service
	previews *refresh.Previewer
	covers   *coverdelivery.Service
	rename   *dirrename.Task
	// updates is the process's one release check (docs/api/update-check.md).
	updates *updatecheck.Service
	// intake runs the unattended Automation Run after a successful scan (ADR 0021).
	intake *intake.Service
}

// buildServices wires the process. Direct file management and the managed task
// paths share one admission control: a file operation is refused while a scan,
// planning session or execution is running, and starting one of those is
// refused while a file operation holds the slot (ADR 0002).
//
// Library scans, manual member refresh and inventory-based tasks share one
// pipeline. Direct file operations preserve inventory move identities before
// refreshing; directory-only tasks bypass scans; covers synchronize exact file deltas
// and metadata's completed cover queue repairs only inventory-sync failures in one scan.
func buildServices(repo *sqlite.Repository, configDir, dataDir, version string) services {
	worksChanged := &notify.Hub{}
	repo.OnCatalogChanged = worksChanged.Notify
	gate := admission.NewGate(repo.HasActiveSession)
	// The background media pass holds the gate's preemptible slot, so it
	// never reads alongside a scan's walk; merges and changed-file syncs kick it,
	// an automatic scan's merge for its own root only.
	prober := media.New("")
	mediaFacts := inventory.NewMediaEnricher(sqlite.NewScanStaging(repo), prober, gate.BeginBackground)
	repo.OnMediaFactsNeeded = mediaFacts.Kick
	librarySvc := library.NewService(repo, gate, repo, filesystem.ResolveMember)
	scanPipeline := inventory.NewPipeline(
		sqlite.NewScanStaging(repo),
		filesystem.WalkRootEntriesParallel,
		filesystem.WalkFolderEntries,
		mediaFacts.KickRoot,
	)
	scanSvc := inventory.NewService(
		scanPipeline,
		repo,
		gate,
		librarySvc.RecordScanState,
	)
	// Task registration: every kind a workset operation can carry. Creation
	// materializes only the requested operation and its seed draft.
	//
	// Generation refreshes inventory; conversion execution checks disk facts
	// without writing inventory. Rename also reads current
	// catalog metadata and immediate directory occupancy.
	outboundProxy := newOutboundProxy(repo, sysproxy.Lookup)
	worksSvc := works.NewService(
		outboundProxy, repo, filesystem.ResolveMember, filesystem.ResolveMemberFile, media.ThumbEngineVersion,
	)
	scraperClient := scraper.NewProxied(outboundProxy.Resolve)
	updates := newUpdateCheck(version, outboundProxy.Resolve)
	metadataSvc := refresh.NewService(worksSvc, repo, scraperClient, scraperClient)
	coverSvc, err := coverdelivery.New(
		coverdelivery.Dependencies{
			Store:           repo,
			Downloader:      coverhttp.NewProxied(outboundProxy.Resolve),
			Source:          scraperClient,
			Files:           filesystem.CoverFiles{},
			Acquire:         gate.BeginManual,
			SyncInventory:   coverInventorySync(repo),
			RefreshSelected: metadataInventoryRefresh(scanPipeline),
		},
	)
	if err != nil {
		fatal("cover delivery", err)
	}
	repo.PlanRetirementGuard = func(write func() error) error {
		return coverSvc.WithPublication(context.Background(), write)
	}
	metadataExecutor := refresh.Executor{Metadata: metadataSvc, Covers: coverSvc}
	renameTask := dirrename.New(repo, filesystem.ReadRenameDirectory, dirrename.ExecutionIO{
		ResolveDirectory: filesystem.ResolveMember,
		Rename:           filesystem.RenameNoReplace,
		Relocate:         repo.RelocateDirectory,
		PendingCovers:    repo.HasPendingRenameCovers,
	})
	worksetSvc := workset.NewService(
		repo,
		0,
		0,
		[]workset.Task{
			conversion.New(
				repo,
				appconfig.NewReader(configDir),
				func() execute.Encoder { return ffmpeg.New(ffmpeg.ToolsConfig{TempDir: filepath.Join(dataDir, "tmp")}) },
				media.ProbeBitrate,
				filesystem.Recover,
				filesystem.IsResolvedWithinRoot,
				conversionIO(scanPipeline),
			),
			renameTask,
			refresh.NewTask(repo, filesystem.CheckWorkDirectory),
		},
		memberInventoryRefresh(scanSvc),
		gate.Enqueue,
		map[string]workset.BatchExecutor{refresh.Kind: metadataExecutor.Run},
	)
	worksetSvc.SetExclusiveEnqueueGuard(gate.EnqueueExclusive)
	return services{
		gate:    gate,
		rename:  renameTask,
		library: librarySvc,
		scan:    scanSvc,
		fileOps: fileops.NewService(
			gate,
			scanSvc.RefreshMember,
			filesystem.Recover,
			filesystem.RenameNoReplace,
			filesystem.IsResolvedWithinRoot,
			repo.MoveInventoryPath,
		).WithMemberRename(repo.RelocateDirectoryAs, repo.HasPendingRenameCovers),
		workset:      worksetSvc,
		catalog:      conversion.NewCatalog(repo, appconfig.NewReader(configDir)),
		works:        worksSvc,
		metadata:     metadataSvc,
		previews:     refresh.NewPreviewer(repo, scraperClient.WithoutThrottleWait()),
		covers:       coverSvc,
		mediaFacts:   mediaFacts,
		worksChanged: worksChanged,
		updates:      updates,
	}
}

// newUpdateCheck builds the release check over the Outbound Proxy. A development
// version has no release to compare with, so it gets no source and reports none
// without any request; a version that is not semantic is skipped by the check.
func newUpdateCheck(version string, proxy func(*url.URL) (*url.URL, error)) *updatecheck.Service {
	if IsDevelopmentVersion(version) {
		return updatecheck.New(version, nil)
	}
	return updatecheck.New(version, githubrelease.NewProxied(proxy, version).Latest)
}

// memberInventoryRefresh registers task-owned member walks in the shared gate.
func memberInventoryRefresh(scanSvc inventory.Service) workset.FolderScan {
	return func(ctx context.Context, folderPath, rootPath string) error {
		release, err := scanSvc.AdmitMemberRefresh(rootPath)
		if err != nil {
			return err
		}
		defer release()
		rel, err := filepath.Rel(filepath.FromSlash(rootPath), filepath.FromSlash(folderPath))
		if err != nil {
			return err
		}
		folder, err := filesystem.ResolveMember(rootPath, filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		return scanSvc.RefreshMember(ctx, folder, rootPath)
	}
}

// coverInventorySync translates cover publication facts into exact inventory
// updates, without invoking scans or changing bindings and audio media facts.
func coverInventorySync(
	repo *sqlite.Repository,
) func(context.Context, coverdelivery.Target, coverdelivery.Publication) error {
	return func(_ context.Context, target coverdelivery.Target, result coverdelivery.Publication) error {
		var changed []inventory.InventoryFile
		if result.File != nil {
			changed = append(changed, *result.File)
		}
		return repo.SyncObservedInventory(
			target.LibraryRoot,
			result.Removed,
			changed,
			nil,
		)
	}
}

// startCoverWorkers restores the persistent queue before accepting requests.
func startCoverWorkers(ctx context.Context, service *coverdelivery.Service) <-chan struct{} {
	if err := service.Recover(ctx); err != nil {
		fatal("recover cover queue", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := service.Run(ctx); err != nil && ctx.Err() == nil {
			slog.Error("cover workers stopped", "err", err)
		}
	}()
	return done
}

// startUpdateCheck runs the process's one release check in the background; it
// ends with ctx, so shutdown does not wait for its network attempts.
func startUpdateCheck(ctx context.Context, service *updatecheck.Service) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		service.Run(ctx)
	}()
	return done
}

func startAutomaticScans(
	ctx context.Context,
	svc services,
	repo *sqlite.Repository,
	scans *scan.Service,
) *autoscan.Scheduler {
	auto, err := autoscan.Start(
		ctx,
		svc.library,
		scans,
		filesystem.Watch(repo.ListInventoryDirectories),
		autoscan.Scope{WorkRoots: repo.ListLibraryWorkRoots, Resolve: filesystem.ResolveMember},
		svc.worksChanged.Notify,
	)
	if err != nil {
		fatal("load automatic scan configuration", err)
	}
	svc.library.OnChange = auto.Reload
	svc.workset.SetExecutionWake(auto.Wake)
	svc.workset.SetIdle(auto.Idle)
	svc.gate.OnIdle = auto.Idle
	return auto
}

// runServer starts the HTTP listener and blocks until the process is killed.
// Startup failures are fatal so CI/dev surfaces them.
func runServer(
	ctx context.Context,
	repo *sqlite.Repository,
	cfg Config,
	server appconfig.ServerConfig,
	webRoot *os.Root,
	logTail *diaglog.Tail,
) {
	httpListener, err := net.Listen("tcp", server.ListenAddress())
	if err != nil {
		fatal("http listen", err)
	}
	httpPort := httpListener.Addr().(*net.TCPAddr).Port

	// The HTTP API is the only client surface. The workset service owns the
	// async planning dispatcher.
	services := buildServices(repo, cfg.ConfigDir, cfg.DataDir, cfg.Version)

	// Startup recovery: any session left queued/running by a previous process
	// is marked interrupted before the dispatcher starts from an empty queue.
	interruptStaleSessions(repo)
	var intakeDone <-chan struct{}
	services.intake, intakeDone = startIntake(ctx, repo, services.workset)
	intakeRuns := &notify.LibraryHub{}
	services.intake.OnRunChanged = intakeRuns.Notify
	retired, retiredDone := startRetiredPlans(ctx, repo)
	for _, err := range services.rename.RecoverInterrupted(ctx, repo) {
		slog.Error("rename startup repair failed", "err", err)
	}

	// Maintenance excludes scans, sessions and file management through their gate.
	// Personal-data edits can still write concurrently. The loop ends with ctx.
	maintenanceOptions := Options{
		ScanRetention:       scanRetention,
		GenerationRetention: generationRetention,
		RetiredCleanup:      retired.kick,
	}
	maintenanceLoop := NewMaintenanceLoop(repo, services.gate.BeginMaintenance, maintenanceOptions)
	cleanupService, cleanupDone := startCleanup(ctx, repo, services.gate)
	// The startup pass runs to completion here, before the server accepts
	// anything: nothing else is alive yet, so it is the cheapest pass the
	// process will ever run, and no client can be refused by it.
	maintenanceLoop.Pass(ctx)
	scans := scan.New(services.scan, services.intake.Dispatch)
	auto := startAutomaticScans(ctx, services, repo, scans)
	services.workset.DispatcherHandle().Start()
	coversDone := startCoverWorkers(ctx, services.covers)
	maintenanceDone := startMaintenance(ctx, maintenanceLoop)
	updatesDone := startUpdateCheck(ctx, services.updates)
	mediaFactsDone := startMediaFacts(ctx, services.mediaFacts)

	handlers := newActiveHandlers(httpapi.NewServer(httpapi.Dependencies{
		Library:        services.library,
		AutoScan:       auto,
		ManualScan:     scans.Manual(auto.Manual),
		RootCheck:      filesystem.CheckLibraryRoot,
		Catalog:        services.catalog,
		Token:          server.Token,
		CORSOrigins:    ParseCORSOrigins(os.Getenv("PREEN_CORS_ORIGINS")),
		Version:        cfg.Version,
		StartedAt:      started,
		DiagnosticLog:  logTail.Export,
		WebRoot:        webRoot,
		Inventory:      services.scan,
		MediaFacts:     services.mediaFacts,
		WorksChanged:   services.worksChanged,
		WatchIntake:    intakeRuns.Subscribe,
		LocalCovers:    repo,
		WorksetService: services.workset,
		FileOps:        services.fileOps,
		Works:          services.works,
		Previews:       services.previews,
		Collections:    collections.NewService(repo),
		Thumbs:         newThumbnails(cfg.DataDir),
		Covers:         services.covers,
		Cleanup:        cleanupService,
		UpdateCheck:    services.updates,
		Intake:         services.intake,
	}))
	requestCtx, cancelRequests := context.WithCancel(context.Background())
	defer cancelRequests()
	httpSrv := &http.Server{
		Handler:           handlers,
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return requestCtx },
	}
	httpSrv.RegisterOnShutdown(cancelRequests)
	go func() {
		if err := httpSrv.Serve(httpListener); err != nil && err != http.ErrServerClosed && ctx.Err() == nil {
			fatal("http serve", err)
		}
	}()

	// Print the ready handshake BEFORE blocking — the dev and e2e launchers
	// read this line to learn the HTTP port
	//nolint:forbidigo // stdout handshake is a wire protocol for the host
	fmt.Println(BuildHandshakeLine(cfg.Version, httpPort))

	// Block until killed
	slog.Info("preen listening", "addr", httpListener.Addr().String(), "data_dir", cfg.DataDir, "version", cfg.Version)
	<-ctx.Done()
	slog.Info("shutting down")
	shutdownBackend(httpSrv, handlers, services.workset.DispatcherHandle(), map[string]<-chan struct{}{
		"automatic scans": auto.Done(),
		"cleanup":         cleanupDone,
		"maintenance":     maintenanceDone,
		"media facts":     mediaFactsDone,
		"covers":          coversDone,
		"retired plans":   retiredDone,
		"update check":    updatesDone,
		"intake":          intakeDone,
	}, repo.Close, os.Exit)
}

// newThumbnails builds the disposable thumbnail cache (ADR 0013): one
// computation per CPU, a bounded queue behind them, about 512 MiB on disk.
func newThumbnails(dataDir string) *thumbnail.Service {
	return thumbnail.New(
		media.ThumbEngine{}, filepath.Join(dataDir, "thumbs"), 512<<20,
		runtime.NumCPU(), 4*runtime.NumCPU(),
	)
}

// startCleanup recovers the cleanup service's interrupted work and ties its
// shutdown to ctx; the channel closes once it stopped.
func startCleanup(
	ctx context.Context,
	repo *sqlite.Repository,
	gate *admission.Gate,
) (*cleanup.Service, <-chan struct{}) {
	service := cleanup.NewService(ctx, repo, gate, cleanup.Options{
		BatchRows: DefaultBatchRows, YieldDelay: DefaultYieldDelay,
	})
	if err := service.Recover(ctx); err != nil {
		fatal("recover cleanup", err)
	}
	done := make(chan struct{})
	go func() { <-ctx.Done(); service.Shutdown(); close(done) }()
	return service, done
}

// startIntake builds the intake service and first marks runs a previous process
// left running as interrupted; nothing resumes. The returned channel closes once
// ctx ended and every dispatched run finished.
func startIntake(
	ctx context.Context,
	repo *sqlite.Repository,
	worksets workset.Service,
) (*intake.Service, <-chan struct{}) {
	svc := intake.NewService(ctx, repo, worksets)
	if err := svc.Recover(); err != nil {
		slog.Error("interrupt stale intake runs failed", "err", err)
	}
	done := make(chan struct{})
	go func() { <-ctx.Done(); svc.Wait(); close(done) }()
	return svc, done
}

// interruptStaleSessions marks leftover queued/running sessions of a previous
// process as interrupted (releasing generation idempotency keys). Scan sessions
// are finalized here as well: their non-terminal states make
// HasActiveScanForRoot refuse planning and execution against the root, and
// retention deletes terminal rows only, so a leftover row would otherwise never
// clear. Execution sessions keep their partial report; nothing is resumed,
// re-encoded or re-deleted.
func interruptStaleSessions(repo *sqlite.Repository) {
	if err := repo.InterruptStaleGenerations(); err != nil {
		slog.Error("interrupt stale generations failed", "err", err)
	}
	if scans, err := repo.InterruptStaleScanSessions(); err != nil {
		slog.Error("interrupt stale scan sessions failed", "err", err)
	} else if scans > 0 {
		slog.Info("interrupted stale scan sessions", "count", scans)
	}
	n, err := repo.InterruptStaleExecutions()
	if err != nil {
		slog.Error("interrupt stale executions failed", "err", err)
		return
	}
	if n > 0 {
		slog.Info("interrupted stale execution sessions", "count", n)
	}
}

// DrainHTTPServer shuts the HTTP server down gracefully; at the deadline (ctx
// done) it force-closes so the drain always returns.
func DrainHTTPServer(
	ctx context.Context,
	httpShutdown func(context.Context) error,
	httpClose func() error,
) {
	done := make(chan error, 1)
	go func() { done <- httpShutdown(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			slog.Error("http shutdown", "err", err)
		}
		if ctx.Err() != nil {
			_ = httpClose()
		}
	case <-ctx.Done():
		_ = httpClose()
	}
}

func conversionIO(scanPipeline *inventory.Pipeline) conversion.ExecutionIO {
	return conversion.ExecutionIO{
		Walk: func(ctx context.Context, roots []string, base string, emit func(string, inventory.DirEntry) error) error {
			return filesystem.WalkSelectedEntriesParallel(
				ctx,
				roots,
				base,
				inventory.DefaultScanWorkers,
				emit,
			)
		},
		Moves: filesystem.ConversionMoves{},
		Files: filesystem.ConversionHandles{},
		Scan: func(ctx context.Context, folders []string, root string, checkCancel func()) error {
			for _, folder := range folders {
				rel, relErr := filepath.Rel(filepath.FromSlash(root), filepath.FromSlash(folder))
				if relErr != nil {
					return relErr
				}
				if _, resolveErr := filesystem.ResolveMember(root, filepath.ToSlash(rel)); resolveErr != nil {
					return resolveErr
				}
			}
			_, err := scanPipeline.ScanFoldersCtx(
				ctx,
				folders,
				root,
				inventory.DefaultScanWorkers,
				inventory.WithProgress(func(inventory.Progress) { checkCancel() }),
			)
			return err
		},
	}
}

func startMediaFacts(ctx context.Context, mediaFacts *inventory.MediaEnricher) <-chan struct{} {
	// The startup kick picks up whatever an earlier process left unmeasured.
	mediaFacts.Kick()
	mediaFactsDone := make(chan struct{})
	go func() {
		defer close(mediaFactsDone)
		mediaFacts.Run(ctx)
	}()

	return mediaFactsDone
}

func startMaintenance(ctx context.Context, loop *Loop) <-chan struct{} {
	maintenanceDone := make(chan struct{})
	go func() {
		defer close(maintenanceDone)
		loop.Run(ctx)
	}()
	return maintenanceDone
}
