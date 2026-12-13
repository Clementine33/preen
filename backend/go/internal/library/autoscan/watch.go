package autoscan

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// Watch registers the inventory, calls ready once, then emits relative parent
// directories until cancellation or loss of coverage.
type Watch func(ctx context.Context, root string, ready func(), emit func(string)) error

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
		st.unwatch = nil
	}
	st.clearWindow()
}

func (st *state) lost() {
	st.loss++
	st.success = time.Time{}
	st.clearWindow()
}

func (s *Scheduler) listen(id string, st *state) {
	if s.watch == nil || st.remote || st.unwatch != nil || s.limited[id] || s.ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	st.watchCtx, st.unwatch = ctx, cancel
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
	emit := func(dir string) {
		s.mu.Lock()
		if st.watchCtx == ctx && ctx.Err() == nil {
			s.changed(id, st, dir)
		}
		s.mu.Unlock()
	}
	s.workers.Go(func() {
		defer cancel()
		err := s.watch(ctx, st.root, ready, emit)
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
	})
}
