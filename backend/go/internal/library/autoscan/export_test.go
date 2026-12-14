package autoscan

import (
	"context"
	"time"
)

func (s *Scheduler) Pending(id string) bool {
	pending, _ := s.Status(id)
	return pending
}

// WallNow lets tests simulate a wall clock that ran on during system suspend.
var WallNow = &wallNow

// Selected exposes the change-batch mapping to table tests.
func (sc Scope) Selected(root string, dirs []string) ([]string, error) {
	return sc.selected(context.Background().Err, root, dirs)
}

// DelayCallback lets both deadlines pass before the second callback runs.
func (s *Scheduler) DelayCallback(id string, hourly bool, delay time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.enabled[id]
	if hourly {
		st.timer.Reset(delay)
	} else {
		st.window.timer.Reset(delay)
	}
}

func RunWatch(ctx context.Context, watch Watch) {
	s := Scheduler{watch: watch}
	s.runWatch(ctx, "a", &state{root: "/music"}, WatchEvents{})
}
