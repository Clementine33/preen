package autoscan

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// Watch emits relative parent directories until cancellation or loss of coverage.
type Watch func(ctx context.Context, root string, events WatchEvents) error

// WatchEvents connects a listener to one scheduler generation. Since and
// SyncDirs carry scan start times for initial and subsequent registration.
// A gap requests catch-up without dropping the live listener or its next batch.
type WatchEvents struct {
	Since    time.Time
	SyncDirs <-chan time.Time
	Ready    func()
	Emit     func(parent string, newDirectory bool)
	Gap      func()
}

var (
	ErrOverflow = errors.New("watch overflow")
	ErrLimit    = errors.New("watch limit reached")
)

func (s *Scheduler) Status(id string) (pending bool, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.enabled[id]
	if st == nil {
		return false, ""
	}
	if !st.remote && s.limited[id] {
		return st.pending(), "watch_limit"
	}
	return st.pending(), st.reason
}

func (st *state) stopWatch() {
	if st.unwatch != nil {
		st.unwatch()
		st.watchCtx = nil
		st.syncDirs = nil
		st.unwatch = nil
	}
	st.clearWindow()
}

func (st *state) lost() {
	st.loss++
	st.success = time.Time{}
	st.clearWindow()
}

func (s *Scheduler) listen(id string, st *state, since time.Time) {
	if s.watch == nil || st.remote || st.unwatch != nil || s.limited[id] || s.ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	st.watchCtx, st.unwatch = ctx, cancel
	syncDirs := make(chan time.Time, 1)
	st.syncDirs = syncDirs
	st.needsSync = false
	st.initialSync = since.IsZero() // Startup inventory can predate an SSD's first scan.
	ready := func() {
		s.mu.Lock()
		changed := st.watchCtx == ctx && st.reason != ""
		if changed {
			st.reason = ""
		}
		s.mu.Unlock()
		if changed {
			s.notify()
		}
	}
	emit := func(dir string, added bool) {
		s.mu.Lock()
		if st.watchCtx == ctx && ctx.Err() == nil {
			st.needsSync = st.needsSync || added
			s.changed(id, st, dir)
		}
		s.mu.Unlock()
	}
	gap := func() {
		s.mu.Lock()
		current := st.watchCtx == ctx && ctx.Err() == nil
		if current {
			st.success = time.Time{}
			st.loss++
			st.needsSync = true
		}
		s.mu.Unlock()
		if current {
			s.notify()
		}
	}
	events := WatchEvents{Since: since, SyncDirs: syncDirs, Ready: ready, Emit: emit, Gap: gap}
	s.workers.Go(func() {
		defer cancel()
		s.runWatch(ctx, id, st, events)
	})
}

func (s *Scheduler) runWatch(ctx context.Context, id string, st *state, events WatchEvents) {
	if ctx.Err() != nil {
		return
	}
	err := s.watch(ctx, st.root, events)
	s.mu.Lock()
	if ctx.Err() != nil || st.watchCtx != ctx {
		s.mu.Unlock()
		return
	}
	st.stopWatch()
	st.lost()
	reason := "watch_unavailable"
	switch {
	case errors.Is(err, ErrOverflow):
		reason = "watch_overflow"
	case errors.Is(err, ErrLimit):
		s.limited[id] = true
		reason = "watch_limit"
	}
	st.reason = reason
	s.mu.Unlock()
	slog.Warn("library watch stopped", "library_id", id, "watch_error", reason, "err", err)
	s.notify()
}
