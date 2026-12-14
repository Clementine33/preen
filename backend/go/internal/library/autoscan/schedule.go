// Package autoscan tracks process-local catch-up needs and attempts ordinary
// library scans after use or local changes, plus an hourly scan
// of each local SSD library (ADR 0022). A debounced change batch confined to
// known Work Roots scans only those roots; catch-up and hourly scans, and any
// batch touching the library root or a Classification Directory, scan the
// whole library.
package autoscan

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library"
)

type Libraries interface {
	List() ([]*library.Library, error)
	RecordScanState(id, status, message string, at time.Time) error
}

type Scanner interface {
	AdmitLibraryScan(string) (func(), error)
	Scan(context.Context, inventory.Request, func(inventory.Event)) (inventory.Result, error)
}

type state struct {
	root        string
	remote      bool
	success     time.Time
	attempted   time.Time
	hourlyDue   time.Time
	cancel      context.CancelFunc
	timer       *time.Timer
	watchCtx    context.Context
	syncDirs    chan time.Time
	needsSync   bool
	initialSync bool
	unwatch     context.CancelFunc
	reason      string
	loss        uint64
	dirty       map[string]struct{}
	window      *window
	idle        uint64
}

func (s *state) stop() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

func hourly(lib *library.Library) bool {
	return !lib.Remote && lib.StorageClass == library.StorageSSD
}

// wallNow drops the monotonic reading, which may pause during system suspend.
var wallNow = func() time.Time { return time.Now().Round(0) }

func (s *state) pending() bool {
	return s != nil && (s.success.IsZero() || s.remote && time.Since(s.success) >= time.Hour)
}

type Scheduler struct {
	ctx     context.Context
	libs    Libraries
	scanner Scanner
	watch   Watch
	scope   Scope
	limited map[string]bool
	notify  func()
	mu      sync.Mutex
	enabled map[string]*state
	workers sync.WaitGroup
	done    chan struct{}
}

// Start loads configuration before admitting requests. No scan or filesystem
// check is needed to establish the initial pending state.
func Start(
	ctx context.Context, libs Libraries, scanner Scanner, watch Watch, scope Scope, notify func(),
) (*Scheduler, error) {
	rows, err := libs.List()
	if err != nil {
		return nil, err
	}
	s := &Scheduler{
		ctx:     ctx,
		libs:    libs,
		scanner: scanner,
		notify:  notify,
		watch:   watch,
		scope:   scope,
		limited: make(map[string]bool),
		enabled: make(map[string]*state),
		done:    make(chan struct{}),
	}
	s.mu.Lock()
	for _, lib := range rows {
		if lib.AutoScan {
			s.enable(lib)
		}
	}
	s.mu.Unlock()
	context.AfterFunc(ctx, func() {
		// Seal registration under the same lock as Wake before joining workers.
		s.mu.Lock()
		for _, st := range s.enabled {
			st.stop()
			st.stopWatch()
		}
		s.enabled = nil
		s.mu.Unlock()
		s.workers.Wait()
		close(s.done)
	})
	return s, nil
}

func (s *Scheduler) Done() <-chan struct{} { return s.done }

// Reload applies a committed library configuration. A nil row means deletion.
func (s *Scheduler) Reload(id string, lib *library.Library) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return
	}
	old := s.enabled[id]
	switch {
	case lib == nil || !lib.AutoScan:
		if old != nil {
			if old.cancel != nil {
				old.cancel()
			}
			old.stop()
			old.stopWatch()
		}
		delete(s.enabled, id)
		if lib == nil {
			delete(s.limited, id)
		}
	case old == nil:
		s.enable(lib)
	default:
		if old.remote != lib.Remote || old.timer != nil && !hourly(lib) {
			if lib.Remote && old.cancel != nil {
				old.cancel()
			}
			old.stopWatch()
			old.remote = lib.Remote
			old.lost()
			old.reason = ""
		}
		// Only a switch into or out of local SSD restarts or cancels the hour.
		if h := hourly(lib); h && old.timer == nil {
			s.arm(id, old)
			if old.reason == "" {
				s.listen(id, old, time.Time{})
			}
		} else if !h {
			old.stop()
		}
	}
}

func (s *Scheduler) enable(lib *library.Library) {
	st := &state{root: lib.RootPath, remote: lib.Remote}
	s.enabled[lib.ID] = st
	if hourly(lib) {
		s.arm(lib.ID, st)
		s.listen(lib.ID, st, time.Time{})
	}
}

// arm schedules hourly ticks; the caller holds mu or owns st exclusively. A
// busy or late tick is skipped rather than made up.
func (s *Scheduler) arm(id string, st *state) {
	st.hourlyDue = wallNow().Add(time.Hour)
	var t *time.Timer
	t = time.AfterFunc(time.Hour, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if st.timer != t || s.enabled[id] != st {
			return
		}
		now := wallNow()
		// A simultaneous change may already have completed before this callback.
		skip := now.Sub(st.hourlyDue) > time.Minute || !st.attempted.Before(st.hourlyDue)
		st.hourlyDue = now.Add(time.Hour)
		t.Reset(time.Hour)
		if !skip {
			s.try(id, st, tick)
		}
	})
	st.timer = t
}

func (s *Scheduler) Wake(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.enabled[id]
	s.expireWindow(st, wallNow())
	s.try(id, st, wake)
}

type trigger int

const (
	wake trigger = iota
	tick
	change
)

func (st *state) eligible(why trigger) bool {
	switch why {
	case wake:
		return st.timer == nil && st.pending() && st.window == nil
	case tick:
		return st.timer != nil
	case change:
		return !st.remote && st.window != nil && !wallNow().Before(st.window.due)
	}
	return false
}

// The change callback can win the lock before the hourly timer.
func (st *state) coalesce(why trigger) trigger {
	late := st.attempted.Sub(st.hourlyDue)
	if why == change && st.timer != nil && late >= 0 && late <= time.Minute {
		return tick
	}
	return why
}

// try starts at most one attempt per library. The caller holds mu.
func (s *Scheduler) try(id string, st *state, why trigger) {
	if s.ctx.Err() != nil || st == nil || st.cancel != nil || !st.eligible(why) {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	st.cancel = cancel
	st.attempted = wallNow()
	why = st.coalesce(why)
	idle := st.idle
	w := st.window
	s.workers.Go(func() {
		defer cancel()
		var release func()
		err := ctx.Err()
		if err == nil {
			release, err = s.scanner.AdmitLibraryScan(st.root)
		}
		s.mu.Lock()
		current := s.enabled[id] == st && ctx.Err() == nil && st.eligible(why)
		if why == change && (st.window != w || w.expired(wallNow())) {
			current = false
		}
		admissionFailed := err != nil && !busy(err)
		pendingChanged := false
		ran := current && err == nil
		if ran {
			narrow := why == change && !st.pending()
			b := st.take()
			s.mu.Unlock()
			b.whole, err = s.scan(ctx, id, st, b, why, narrow)
			s.mu.Lock()
			if s.enabled[id] == st {
				before := st.pending()
				s.finish(id, st, b, err)
				pendingChanged = before != st.pending()
			}
		} else if current && admissionFailed {
			st.lost()
		}
		s.mu.Unlock()
		if admissionFailed && ctx.Err() == nil {
			slog.Error("automatic scan admission failed", "library_id", id, "err", err)
		}
		if release != nil {
			release()
			idle++ // Ignore the synchronous Gate hint from our own release.
		}
		s.mu.Lock()
		st.cancel = nil
		notify := pendingChanged || current && !busy(err)
		if s.enabled[id] == st && st.window != nil {
			notify = s.resume(id, st, st.idle > idle || ran && !busy(err)) || notify
		}
		s.mu.Unlock()
		if notify {
			s.notify()
		}
	})
}

// scan narrows a change batch to its Work Roots when allowed, else scans the whole library.
func (s *Scheduler) scan(ctx context.Context, id string, st *state, b batch, why trigger, narrow bool) (bool, error) {
	check := func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.enabled[id] != st || st.loss != b.loss || narrow && st.remote {
			return context.Canceled
		}
		if why == change && b.window != nil && b.window.expired(wallNow()) {
			return context.Canceled
		}
		return ctx.Err()
	}
	root, dirty := st.root, b.paths
	req := inventory.Request{LibraryID: id, RootPath: root, Automatic: true, DirtyDirectories: dirty}
	if narrow {
		var err error
		if req.SelectedRoots, err = s.scope.selected(check, root, dirty); err != nil {
			if stopped := check(); stopped != nil {
				return false, stopped
			}
			failure := inventory.ScanFailure(err)
			if recordErr := s.libs.RecordScanState(id, "failed", failure.Message, time.Now()); recordErr != nil {
				slog.Error("scan outcome recording failed", "library_id", id, "err", recordErr)
			}
			slog.Error("automatic scan work root rejected", "library_id", id, "code", failure.Code, "err", err)
			return false, failure
		}
	}
	if err := check(); err != nil {
		return false, err
	}
	req.BeforeStat = check
	_, err := s.scanner.Scan(ctx, req, nil)
	return req.SelectedRoots == nil, err
}

func busy(err error) bool {
	if e, ok := inventory.AsError(err); ok {
		switch e.Code {
		case "EXECUTION_IN_PROGRESS", "GENERATION_IN_PROGRESS", "SCAN_IN_PROGRESS":
			return true
		}
	}
	return admission.IsBusy(err)
}
