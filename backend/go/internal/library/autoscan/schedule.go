// Package autoscan tracks process-local catch-up needs and attempts ordinary
// library scans only when the library has just been used, plus an hourly scan
// of each local SSD library (ADR 0022).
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
	root    string
	remote  bool
	success time.Time
	cancel  context.CancelFunc
	timer   *time.Timer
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
	notify  func()
	reload  sync.Mutex
	mu      sync.Mutex
	enabled map[string]*state
	workers sync.WaitGroup
	done    chan struct{}
}

// Start loads configuration before admitting requests. No scan or filesystem
// check is needed to establish the initial pending state.
func Start(ctx context.Context, libs Libraries, scanner Scanner, notify func()) (*Scheduler, error) {
	rows, err := libs.List()
	if err != nil {
		return nil, err
	}
	s := &Scheduler{
		ctx:     ctx,
		libs:    libs,
		scanner: scanner,
		notify:  notify,
		enabled: make(map[string]*state),
		done:    make(chan struct{}),
	}
	for _, lib := range rows {
		if lib.AutoScan {
			st := &state{root: lib.RootPath, remote: lib.Remote}
			s.enabled[lib.ID] = st
			if hourly(lib) {
				s.arm(lib.ID, st)
			}
		}
	}
	context.AfterFunc(ctx, func() {
		// Seal registration under the same lock as Wake before joining workers.
		s.mu.Lock()
		for _, st := range s.enabled {
			st.stop()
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
		}
		delete(s.enabled, id)
	case old == nil:
		st := &state{root: lib.RootPath, remote: lib.Remote}
		s.enabled[id] = st
		if hourly(lib) {
			s.arm(id, st)
		}
	default:
		if old.pending() {
			old.success = time.Time{}
		}
		old.remote = lib.Remote
		// Only a switch into or out of local SSD restarts or cancels the hour.
		if h := hourly(lib); h && old.timer == nil {
			s.arm(id, old)
		} else if !h {
			old.stop()
		}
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
		late := wallNow().Sub(due) > time.Minute
		due = wallNow().Add(time.Hour)
		t.Reset(time.Hour)
		if !late {
			s.try(id, st, true)
		}
	})
	st.timer = t
}

func (s *Scheduler) Pending(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled[id].pending()
}

// ManualSuccess captures this enablement so an older scan cannot clear a
// subsequent disable/re-enable. The caller owns the manual scan's context.
func (s *Scheduler) ManualSuccess(id string) func() {
	s.mu.Lock()
	st := s.enabled[id]
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if st != nil && s.enabled[id] == st {
			st.success = time.Now().UTC()
		}
	}
}

func (s *Scheduler) Wake(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.try(id, s.enabled[id], false)
}

// try starts at most one attempt per library; the caller holds mu. Timed
// attempts scan even when nothing is pending.
func (s *Scheduler) try(id string, st *state, timed bool) {
	if s.ctx.Err() != nil || st == nil || st.cancel != nil || !timed && !st.pending() {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	st.cancel = cancel
	s.workers.Go(func() {
		defer cancel()
		ran, err := s.attempt(ctx, id, st, timed)
		s.mu.Lock()
		st.cancel = nil
		if ran && err == nil {
			st.success = time.Now().UTC()
		}
		s.mu.Unlock()
		if ran {
			s.notify()
		}
	})
}

func (s *Scheduler) attempt(ctx context.Context, id string, st *state, timed bool) (bool, error) {
	if ctx.Err() != nil {
		return false, nil
	}
	release, err := s.scanner.AdmitLibraryScan(st.root)
	if err != nil {
		if !busy(err) {
			slog.Error("automatic scan admission failed", "library_id", id, "err", err)
		}
		return false, err
	}
	defer release()
	s.mu.Lock()
	// A timed attempt lapses if the library left local ssd while it waited.
	current := s.enabled[id] == st && (timed && st.timer != nil || st.pending())
	s.mu.Unlock()
	if !current || ctx.Err() != nil {
		return false, nil
	}
	_, err = s.scanner.Scan(ctx, inventory.Request{LibraryID: id, RootPath: st.root, Automatic: true}, nil)
	return !busy(err), err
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
