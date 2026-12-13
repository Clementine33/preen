// Package autoscan tracks process-local catch-up needs and attempts ordinary
// library scans only when the library has just been used.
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
}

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
			s.enabled[lib.ID] = &state{root: lib.RootPath, remote: lib.Remote}
		}
	}
	context.AfterFunc(ctx, func() {
		// Seal registration under the same lock as Wake before joining workers.
		s.mu.Lock()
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
		if old != nil && old.cancel != nil {
			old.cancel()
		}
		delete(s.enabled, id)
	case old == nil:
		s.enabled[id] = &state{root: lib.RootPath, remote: lib.Remote}
	default:
		if old.pending() {
			old.success = time.Time{}
		}
		old.remote = lib.Remote
	}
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
	st := s.enabled[id]
	if s.ctx.Err() != nil || !st.pending() || st.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	st.cancel = cancel
	s.workers.Go(func() {
		defer cancel()
		ran, err := s.attempt(ctx, id, st)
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

func (s *Scheduler) attempt(ctx context.Context, id string, st *state) (bool, error) {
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
	current := s.enabled[id] == st && st.pending()
	s.mu.Unlock()
	if !current || ctx.Err() != nil {
		return false, nil
	}
	_, err = s.scanner.Scan(ctx, inventory.Request{LibraryID: id, RootPath: st.root}, nil)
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
