package inventory

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Clementine33/preen/backend/internal/notify"
)

const (
	// mediaProbeWorkers is the fallback for candidates without a library limit.
	mediaProbeWorkers = 8
	// mediaBatchSize bounds how much a preempted pass can lose: facts are
	// written back after every batch, and once more when the pass is stopped.
	mediaBatchSize = 64
	// mediaRetryDelay paces the retries of a pass that was refused admission or
	// preempted. Only global requests retry indefinitely.
	mediaRetryDelay = 2 * time.Second
)

// MediaFactsStore is the inventory the enricher reads its candidates from and
// writes measured facts back to.
type MediaFactsStore interface {
	// EntriesMissingMediaFacts lists, in (directory path, filename) order after the given path, up to
	// limit files whose dimensions, duration or encoded bitrate are still
	// unknown, scanned under root ("" for every root).
	EntriesMissingMediaFacts(root, after string, limit int) ([]MediaCandidate, error)
	UpdateEntryMediaFacts(updates []MediaFactsUpdate) error
	// MediaFactsCounts counts, per library, the files still missing facts,
	// split in the same (directory path, filename) order as candidates; files
	// outside a non-empty root are not pending, since that pass skips them.
	MediaFactsCounts(root, after string) ([]LibraryMediaCounts, error)
}

// BeginBackground takes the preemptible admission slot: stop is called when
// other work needs the slot, and the returned release frees it.
type BeginBackground func(stop func()) (release func(), err error)

// MediaEnricher measures the media facts the inventory does not know yet -
// image dimensions, audio duration, the bitrate of encoded audio - in the
// background, after scans or exact synchronization record entries (ADR 0013).
// It never runs alongside a scan's walk or anything else the admission slot serializes: it holds the
// preemptible slot, and whatever arrives stops it and waits for its last write.
//
// A pass runs only when kicked (a scan or member refresh merged, exact file
// synchronization changed files, or the process started), so a file that cannot
// be measured is retried once per kick, never in a loop. Unknown is a value, not
// a failure: the facts stay NULL. An Automatic Scan's kick names its library
// root and its pass visits only that root, so it never wakes another library's
// disk (ADR 0022); every other kick spans every root.
type MediaEnricher struct {
	store  MediaFactsStore
	prober MediaProber
	begin  BeginBackground
	kick   chan struct{}
	hub    notify.Hub

	// pending holds the requests not yet served: a global one, which covers
	// every root, and distinct roots in arrival order. kick only wakes Run.
	pendingMu     sync.Mutex
	pendingGlobal bool
	pendingRoots  []mediaRequest

	// status is the pass's published state (see publish); statusHub signals its
	// changes, separately from hub so measured facts and progress stay distinct.
	statusHub notify.Hub
	statusMu  sync.Mutex
	status    MediaFactsStatus
	countedAt time.Time

	// Workers overrides the probe width; zero uses the candidate library limits.
	Workers int
}

type mediaRequest struct {
	root      string
	requested time.Time
}

func (r mediaRequest) expired() bool {
	return r.root != "" && time.Since(r.requested) >= 10*time.Minute
}

// NewMediaEnricher creates the enricher. A nil begin runs every pass without
// admission, the state tests run in.
func NewMediaEnricher(store MediaFactsStore, prober MediaProber, begin BeginBackground) *MediaEnricher {
	return &MediaEnricher{
		store: store, prober: prober, begin: begin, kick: make(chan struct{}, 1),
		status: MediaFactsStatus{State: MediaFactsIdle, Libraries: []LibraryMediaCounts{}},
	}
}

func (e *MediaEnricher) pendingIndex(root string) int {
	return slices.IndexFunc(e.pendingRoots, func(r mediaRequest) bool { return r.root == root })
}

// Kick asks for a pass over every root. It never blocks: a kick that arrives
// while a pass is running is kept, and makes that pass start over from the
// beginning at its next admission attempt (see pass).
func (e *MediaEnricher) Kick() { e.KickRoot("") }

// KickRoot asks for a pass over the files scanned under root only; "" is Kick.
// Requests for different roots are each served, one pass per root.
func (e *MediaEnricher) KickRoot(root string) {
	e.pendingMu.Lock()
	if root == "" {
		e.pendingGlobal = true
	} else {
		// Drop the monotonic reading so suspend counts toward the admission window.
		req := mediaRequest{root, time.Now().Round(0)}
		if i := e.pendingIndex(root); i >= 0 {
			e.pendingRoots[i] = req
		} else {
			e.pendingRoots = append(e.pendingRoots, req)
		}
	}
	e.pendingMu.Unlock()
	select {
	case e.kick <- struct{}{}:
	default:
	}
}

// Run serves kicks until ctx is cancelled.
func (e *MediaEnricher) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.kick:
		}
		e.pass(ctx)
	}
}

// pass serves the pending requests one scope at a time and publishes idle once
// none is left, so a request arriving meanwhile keeps it running.
func (e *MediaEnricher) pass(ctx context.Context) {
	req, ok := e.take()
	if !ok {
		return
	}
	for ok {
		if !e.serve(ctx, req) {
			return
		}
		req, ok = e.take()
	}
	e.settle(ctx, MediaFactsIdle, "", pastEveryPath)
}

// serve walks every candidate of its scope once, in (directory path, filename)
// order, resuming after each refusal or preemption from the last batch it
// finished; the scope survives the retries. A request that covers the running
// scope (see restart) sends it back to the beginning before its next admission
// attempt, so files before the cursor are always ones measured since the latest
// such request. False means the process is shutting down.
func (e *MediaEnricher) serve(ctx context.Context, req mediaRequest) bool {
	after := ""
	for {
		if e.restart(&req) {
			after = ""
		}
		if req.expired() || e.admitted(ctx, req, &after) {
			return ctx.Err() == nil
		}
		e.settle(ctx, MediaFactsPaused, req.root, after)
		if !sleep(ctx, mediaRetryDelay) {
			return false
		}
	}
}

// take removes the next request to serve: a global one first, which covers
// every pending root, otherwise the oldest root.
func (e *MediaEnricher) take() (mediaRequest, bool) {
	e.pendingMu.Lock()
	defer e.pendingMu.Unlock()
	if e.pendingGlobal {
		e.pendingGlobal, e.pendingRoots = false, nil
		return mediaRequest{}, true
	}
	if len(e.pendingRoots) == 0 {
		return mediaRequest{}, false
	}
	req := e.pendingRoots[0]
	e.pendingRoots = e.pendingRoots[1:]
	return req, true
}

// restart takes a pending request that covers the running scope: a global one,
// which widens a root's pass to every root, or a repeat of the same scope.
// Other roots stay pending for their own passes.
func (e *MediaEnricher) restart(req *mediaRequest) bool {
	e.pendingMu.Lock()
	defer e.pendingMu.Unlock()
	if e.pendingGlobal {
		e.pendingGlobal, e.pendingRoots, *req = false, nil, mediaRequest{}
		return true
	}
	if i := e.pendingIndex(req.root); i >= 0 {
		*req = e.pendingRoots[i]
		e.pendingRoots = slices.Delete(e.pendingRoots, i, i+1)
		return true
	}
	return false
}

// settle publishes a state change unless the process is shutting down, when the
// store may already be closing.
func (e *MediaEnricher) settle(ctx context.Context, state MediaFactsState, root, after string) {
	if ctx.Err() == nil {
		e.publish(state, root, after, false)
	}
}

// admitted runs batches while it holds the slot. It reports true when the pass
// is over: every candidate visited, or the store failing (the next kick tries
// again). False means refused or preempted: retry later.
func (e *MediaEnricher) admitted(ctx context.Context, req mediaRequest, after *string) bool {
	passCtx, stop := context.WithCancel(ctx)
	defer stop()
	release := func() {}
	if e.begin != nil {
		var err error
		if release, err = e.begin(stop); err != nil {
			return false
		}
	}
	defer release()
	if req.expired() {
		return true
	}
	root := req.root
	e.settle(ctx, MediaFactsRunning, root, *after)

	for passCtx.Err() == nil {
		batch, err := e.store.EntriesMissingMediaFacts(root, *after, mediaBatchSize)
		if err != nil || len(batch) == 0 {
			return true
		}
		updates := e.measure(passCtx, batch)
		// Written even when stopped mid-batch: the facts are measured, and the
		// release (deferred above) waits for this write.
		if len(updates) > 0 {
			if err := e.store.UpdateEntryMediaFacts(updates); err != nil {
				return true
			}
			e.notify()
		}
		if passCtx.Err() != nil {
			break
		}
		// Only a whole batch moves the cursor; a stopped one is asked again,
		// and its measured files no longer qualify.
		*after = batch[len(batch)-1].Path
		e.publish(MediaFactsRunning, root, *after, true)
	}
	return ctx.Err() != nil
}

// measure freezes the most conservative candidate limit for the whole batch.
func (e *MediaEnricher) measure(ctx context.Context, batch []MediaCandidate) []MediaFactsUpdate {
	workers := e.Workers
	if workers <= 0 {
		workers = len(batch)
		for _, candidate := range batch {
			width := candidate.ProbeWorkers
			if width <= 0 {
				width = mediaProbeWorkers
			}
			workers = min(workers, width)
		}
	}
	var updates []MediaFactsUpdate
	var mu sync.Mutex
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(workers, len(batch)) {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= len(batch) || ctx.Err() != nil {
					return
				}
				if u, ok := e.probe(ctx, batch[i]); ok {
					mu.Lock()
					updates = append(updates, u)
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
	return updates
}

// probe measures one candidate; false means unmeasurable, which stays NULL
// rather than zero.
func (e *MediaEnricher) probe(ctx context.Context, c MediaCandidate) (MediaFactsUpdate, bool) {
	u := MediaFactsUpdate{Path: c.Path}
	var err error
	switch {
	case strings.HasPrefix(c.Format, "image/"):
		u.Width, u.Height, err = e.prober.ImageDimensions(ctx, c.Path)
	case strings.HasPrefix(c.Format, "audio/"):
		u.DurationSec, u.Bitrate, err = e.prober.AudioFacts(ctx, c.Path)
	default:
		slog.Warn("media facts unmeasurable", "path", c.Path, "format", c.Format)
		return u, false
	}
	ok := err == nil && (u.Width > 0 || u.DurationSec > 0 || u.Bitrate > 0)
	if !ok && ctx.Err() == nil {
		// The status counts these; the log names them (docs/api/diagnostics.md).
		attrs := []any{"path", c.Path, "format", c.Format}
		if err != nil {
			attrs = append(attrs, "err", err)
		}
		slog.Warn("media facts unmeasurable", attrs...)
	}
	return u, ok
}

// sleep waits d and reports false when ctx ends first.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
