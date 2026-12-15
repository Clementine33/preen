// Package autoscan owns process-local catch-up needs, dirty batches and the
// eligibility checks for automatic attempts. It requests ordinary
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
	"github.com/Clementine33/preen/backend/internal/library/scan"
)

type Libraries interface {
	List() ([]*library.Library, error)
	RecordScanState(id, status, message string, at time.Time) error
}

type Scanner interface {
	Automatic(context.Context, scan.Target, scan.Prepare) (admitted bool, err error)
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
	return s != nil && (s.success.IsZero() || (s.remote || s.reason != "") && time.Since(s.success) >= time.Hour)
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
			old.lost()
			s.resetWatchReason(lib, old)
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

func (s *Scheduler) resetWatchReason(lib *library.Library, st *state) {
	st.remote = lib.Remote
	st.reason = ""
	if !st.remote && s.limited[lib.ID] {
		st.reason = "watch_limit"
	}
}

func (s *Scheduler) enable(lib *library.Library) {
	st := &state{root: lib.RootPath}
	s.resetWatchReason(lib, st)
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
	idle, w := st.idle, st.window
	// Revalidate under mu after admission, including a refused admission.
	current := func() bool {
		return s.enabled[id] == st && ctx.Err() == nil && st.eligible(why) &&
			(why != change || st.window == w && !w.expired(wallNow()))
	}
	s.workers.Go(func() {
		defer cancel()
		var ran, pendingChanged bool
		target := scan.Target{LibraryID: id, RootPath: st.root}
		admitted, err := s.scanner.Automatic(ctx, target, func() (scan.Batch, error) {
			s.mu.Lock()
			if !current() {
				s.mu.Unlock()
				return scan.Batch{}, context.Canceled
			}
			ran = true
			narrow := why == change && !st.pending()
			b := st.take()
			s.mu.Unlock()

			prepared, prepareErr := s.prepare(ctx, id, st, b, why, narrow)
			b.whole = prepareErr == nil && prepared.Selected == nil
			prepared.Finish = func(scanErr error) {
				s.mu.Lock()
				defer s.mu.Unlock()
				if s.enabled[id] == st {
					before := st.pending()
					s.finish(id, st, b, scanErr)
					pendingChanged = before != st.pending()
				}
			}
			return prepared, prepareErr
		})
		if admitted {
			idle++ // Ignore the synchronous Gate hint from our own release.
		} else if !busy(err) && ctx.Err() == nil {
			slog.Error("automatic scan admission failed", "library_id", id, "err", err)
		}
		s.mu.Lock()
		failedAdmission := !admitted && current() && !busy(err)
		if failedAdmission {
			st.lost()
		}
		st.cancel = nil
		notify := pendingChanged || failedAdmission || ran && !busy(err)
		if s.enabled[id] == st && st.window != nil {
			notify = s.resume(id, st, st.idle > idle || ran && !busy(err)) || notify
		}
		s.mu.Unlock()
		if notify {
			s.notify()
		}
	})
}

// prepare narrows a change batch to its Work Roots when allowed, else scans the whole library.
func (s *Scheduler) prepare(
	ctx context.Context,
	id string,
	st *state,
	b batch,
	why trigger,
	narrow bool,
) (scan.Batch, error) {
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
	prepared := scan.Batch{Dirty: b.paths, Check: check}
	if !narrow {
		return prepared, nil
	}
	selected, err := s.scope.selected(check, st.root, b.paths)
	if err != nil {
		if stopped := check(); stopped != nil {
			return scan.Batch{}, stopped
		}
		failure := inventory.ScanFailure(err)
		if recordErr := s.libs.RecordScanState(id, "failed", failure.Message, time.Now()); recordErr != nil {
			slog.Error("scan outcome recording failed", "library_id", id, "err", recordErr)
		}
		slog.Error("automatic scan work root rejected", "library_id", id, "code", failure.Code, "err", err)
		return scan.Batch{}, failure
	}
	prepared.Selected = selected
	return prepared, nil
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
