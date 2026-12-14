package autoscan

import (
	"maps"
	"slices"
	"time"
)

type window struct {
	due, end time.Time
	timer    *time.Timer
	blocked  bool
}

// Allow ordinary timer jitter at the hard deadline, but never replay a
// blocked attempt or a timer delayed by suspend.
func (w *window) expired(now time.Time) bool {
	return now.After(w.end.Add(time.Second)) || w.blocked && !now.Before(w.end)
}

func (st *state) clearWindow() {
	if st.window != nil {
		st.window.timer.Stop()
		st.window = nil
	}
}

func (s *Scheduler) expireWindow(st *state, now time.Time) {
	if st != nil && st.window != nil && st.window.expired(now) {
		st.lost()
		s.notify()
	}
}

func (s *Scheduler) changed(id string, st *state, dir string) {
	now := wallNow()
	s.expireWindow(st, now)
	if st.dirty == nil {
		st.dirty = make(map[string]struct{})
	}
	st.dirty[dir] = struct{}{}
	if st.window == nil {
		st.window = &window{end: now.Add(10 * time.Minute)}
	}
	w := st.window
	w.due = now.Add(time.Minute)
	if w.due.After(w.end) {
		w.due = w.end
	}
	if w.timer == nil || w.blocked {
		w.blocked = false
		s.armChange(id, st, w, w.due)
	}
}

// A burst moves due without creating a timer per record. Recheck the wall
// clock when the original timer fires, including after system suspend.
func (s *Scheduler) armChange(id string, st *state, w *window, target time.Time) {
	if w.timer != nil {
		w.timer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(target.Sub(wallNow()), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.enabled[id] != st || st.window != w || w.timer != timer {
			return
		}
		now := wallNow()
		switch {
		case w.expired(now):
			st.lost()
			s.notify()
		case w.blocked:
			s.armChange(id, st, w, w.end)
		case now.Before(w.due):
			s.armChange(id, st, w, w.due)
		case st.cancel == nil:
			s.try(id, st, change)
		default:
			if s.resume(id, st, false) {
				s.notify()
			}
		}
	})
	w.timer = timer
}

// Idle expires stale windows and retries only changes blocked by admission.
func (s *Scheduler) Idle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := wallNow()
	for id, st := range s.enabled {
		s.expireWindow(st, now)
		if st.cancel != nil {
			st.idle++
			continue
		}
		if w := st.window; w != nil && w.blocked && s.resume(id, st, true) {
			s.notify()
		}
	}
}

func (s *Scheduler) resume(id string, st *state, retry bool) bool {
	w := st.window
	now := wallNow()
	switch {
	case !now.Before(w.end):
		st.lost()
		return true
	case now.Before(w.due):
		s.armChange(id, st, w, w.due)
	case retry && st.cancel == nil:
		s.try(id, st, change)
	default:
		w.blocked = true
		s.armChange(id, st, w, w.end)
	}
	return false
}

type batch struct {
	paths     []string
	window    *window
	loss      uint64
	needsSync bool
	whole     bool
	started   time.Time
}

func (st *state) take() batch {
	b := batch{
		paths: slices.Collect(maps.Keys(st.dirty)), window: st.window, loss: st.loss,
		needsSync: st.needsSync,
		started:   wallNow(),
	}
	st.needsSync = false
	st.dirty = nil
	st.clearWindow()
	return b
}

// Manual snapshots after admission, just like an automatic attempt.
func (s *Scheduler) Manual(id string) ([]string, func(error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.enabled[id]
	if st == nil {
		return nil, nil
	}
	b := st.take()
	b.whole = true
	return b.paths, func(err error) {
		s.mu.Lock()
		changed := false
		if s.enabled[id] == st {
			before := st.pending()
			s.finish(id, st, b, err)
			if busy(err) && st.window != nil {
				s.resume(id, st, false)
			}
			changed = before != st.pending()
		}
		s.mu.Unlock()
		if changed {
			s.notify()
		}
	}
}

func (s *Scheduler) finish(id string, st *state, b batch, err error) {
	if err == nil && st.loss == b.loss {
		st.success = time.Now().UTC()
		if st.syncDirs == nil {
			s.listen(id, st, b.started)
		} else if b.needsSync || b.whole && st.initialSync {
			st.initialSync = false
			// A queued refresh will read the latest committed inventory.
			select {
			case st.syncDirs <- b.started:
			default:
			}
		}
		return
	}
	st.needsSync = st.needsSync || b.needsSync
	if err == nil {
		return
	}
	if len(b.paths) > 0 && st.dirty == nil {
		st.dirty = make(map[string]struct{})
	}
	for _, dir := range b.paths {
		st.dirty[dir] = struct{}{}
	}
	if !busy(err) {
		st.success = time.Time{}
		return
	}
	if b.window != nil && b.loss == st.loss {
		switch {
		case !wallNow().Before(b.window.end):
			st.success = time.Time{}
		case st.window == nil:
			st.window = b.window
		case b.window.end.Before(st.window.end):
			// The latest change sets quiet time, the first sets the hard deadline.
			st.window.end = b.window.end
			if st.window.due.After(st.window.end) {
				st.window.due = st.window.end
			}
		}
	}
}
