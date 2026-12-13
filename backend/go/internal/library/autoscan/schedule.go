// Package autoscan tracks process-local catch-up needs and attempts ordinary
// library scans after use or local changes, plus an hourly scan
// of each local SSD library (ADR 0022). A debounced change batch confined to
// known Work Roots scans only those roots; catch-up and hourly scans, and any
// batch touching the library root or a Classification Directory, scan the
// whole library.
package autoscan

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library"
)

type Libraries interface {
	List() ([]*library.Library, error)
	Get(string) (*library.Library, error)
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
	reload  sync.Mutex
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

// Reload serializes post-commit reads so overlapping edits cannot install a stale row.
func (s *Scheduler) Reload(id string) {
	s.reload.Lock()
	defer s.reload.Unlock()
	if s.ctx.Err() != nil {
		return
	}
	lib, err := s.libs.Get(id)
	if err != nil && !errors.Is(err, library.ErrLibraryNotFound) {
		slog.Error("automatic scan configuration reload failed", "library_id", id, "err", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return
	}
	old := s.enabled[id]
	switch {
	case err != nil || !lib.AutoScan:
		if old != nil {
			if old.cancel != nil {
				old.cancel()
			}
			old.stop()
			old.stopWatch()
		}
		delete(s.enabled, id)
		if errors.Is(err, library.ErrLibraryNotFound) {
			delete(s.limited, id)
		}
	case old == nil:
		s.enable(lib)
	default:
		if old.remote != lib.Remote {
			old.stopWatch()
			old.remote = lib.Remote
			if !lib.Remote || len(old.dirty) > 0 {
				old.lost()
			}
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
	due := wallNow().Add(time.Hour)
	var t *time.Timer
	t = time.AfterFunc(time.Hour, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if st.timer != t || s.enabled[id] != st {
			return
		}
		now := wallNow()
		// A simultaneous change may already have completed before this callback.
		skip := now.Sub(due) > time.Minute || !st.attempted.Before(due)
		due = now.Add(time.Hour)
		t.Reset(time.Hour)
		if !skip {
			s.try(id, st, tick)
		}
	})
	st.timer = t
}

func (s *Scheduler) Pending(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled[id].pending()
}

func (s *Scheduler) Wake(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.try(id, s.enabled[id], wake)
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
		return st.pending() && st.window == nil
	case tick:
		return st.timer != nil && (st.window == nil || !wallNow().Before(st.window.due))
	case change:
		return st.window != nil && !wallNow().Before(st.window.due)
	}
	return false
}

// try starts at most one attempt per library. The caller holds mu.
func (s *Scheduler) try(id string, st *state, why trigger) {
	if s.ctx.Err() != nil || st == nil || st.cancel != nil || !st.eligible(why) {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	st.cancel = cancel
	st.attempted = wallNow()
	idle := st.idle
	w := st.window
	s.workers.Go(func() {
		defer cancel()
		if ctx.Err() != nil {
			return
		}
		release, err := s.scanner.AdmitLibraryScan(st.root)
		s.mu.Lock()
		current := s.enabled[id] == st && ctx.Err() == nil && st.eligible(why)
		if why == change && (st.window != w || w.expired(wallNow())) {
			current = false
		}
		ran := current && err == nil
		if ran {
			narrow := why == change && !st.pending()
			batch := st.take(why != change)
			s.mu.Unlock()
			err = s.scan(ctx, id, st.root, batch.paths, narrow)
			s.mu.Lock()
			if s.enabled[id] == st {
				s.finish(id, st, batch, err)
			}
		} else if current && err != nil && !busy(err) {
			st.lost()
		}
		s.mu.Unlock()
		if !ran && err != nil && !busy(err) {
			slog.Error("automatic scan admission failed", "library_id", id, "err", err)
		}
		if release != nil {
			release()
			idle++ // Ignore the synchronous Gate hint from our own release.
		}
		s.mu.Lock()
		st.cancel = nil
		notify := current && !busy(err)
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
func (s *Scheduler) scan(ctx context.Context, id, root string, dirty []string, narrow bool) error {
	req := inventory.Request{LibraryID: id, RootPath: root, Automatic: true, DirtyDirectories: dirty}
	if narrow {
		var err error
		if req.SelectedRoots, err = s.scope.selected(root, dirty); err != nil {
			slog.Error("automatic scan work root rejected", "library_id", id, "err", err)
			return err
		}
	}
	_, err := s.scanner.Scan(ctx, req, nil)
	return err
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
