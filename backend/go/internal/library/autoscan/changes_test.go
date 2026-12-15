package autoscan_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/library/autoscan"
)

type listener struct {
	starts, stops int
	events        autoscan.WatchEvents
	fail          chan error
}

func (l *listener) watch(ctx context.Context, root string, events autoscan.WatchEvents) error {
	if root != "/music" {
		panic("wrong root")
	}
	l.starts++
	defer func() { l.stops++ }()
	l.events = events
	events.Ready()
	select {
	case err := <-l.fail:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *listener) emit(dir string) { l.events.Emit(dir, false) }

func watching(t *testing.T, class library.StorageClass) (*ports, *listener, *autoscan.Scheduler, context.CancelFunc) {
	t.Helper()
	l := &listener{fail: make(chan error)}
	p := &ports{lib: &library.Library{ID: "a", RootPath: "/music", AutoScan: true, StorageClass: class}, watch: l.watch}
	s, cancel := start(t, p)
	p.onRelease = s.Idle
	synctest.Wait()
	return p, l, s, cancel
}

func TestDebounce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l, s, cancel := watching(t, library.StorageSSD)
		defer cancel()
		l.emit("")
		l.emit("")
		s.Wake("a")
		advance(s, 59*time.Second)
		if p.admits != 0 {
			t.Fatal("pending bypassed debounce")
		}
		p.onScan = func() { l.emit("") }
		advance(s, time.Second)
		if p.scans != 1 || !slices.Equal(p.dirty, []string{""}) || s.Pending("a") {
			t.Fatalf("first scan: %+v", p)
		}
		p.onScan = nil
		advance(s, time.Minute)
		if p.scans != 2 || !slices.Equal(p.dirty, []string{""}) {
			t.Fatal("lost second write")
		}
		for range 20 {
			l.emit("album")
			advance(s, 30*time.Second)
		}
		if p.scans != 3 || !slices.Equal(p.dirty, []string{"album"}) {
			t.Fatalf("deadline: %+v", p)
		}
	})
}

func TestBusyChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l, s, cancel := watching(t, library.StorageHDD)
		defer cancel()
		s.Reload("a", p.lib)
		advance(s, time.Hour)
		if l.starts != 0 {
			t.Fatal("cold registration")
		}
		s.Wake("a")
		synctest.Wait()
		if l.starts != 1 {
			t.Fatal("missing warm registration")
		}
		p.admitErr = &admission.BusyError{}
		l.emit("a")
		advance(s, 2*time.Minute)
		if p.admits != 2 || s.Pending("a") {
			t.Fatal("busy loop or premature expiry")
		}
		p.admitErr = nil
		p.scanErr = inventory.NewError(inventory.ErrKindConflict, "SCAN_IN_PROGRESS", "busy", nil)
		s.Idle()
		synctest.Wait()
		if p.admits != 3 {
			t.Fatal("own release retried")
		}
		p.onScan = func() { l.emit("new") }
		s.Idle()
		synctest.Wait()
		p.onScan, p.scanErr = nil, nil
		advance(s, 59*time.Second)
		if p.scans != 3 {
			t.Fatal("retried before quiet deadline")
		}
		advance(s, time.Second)
		slices.Sort(p.dirty)
		if p.scans != 4 || !slices.Equal(p.dirty, []string{"a", "new"}) {
			t.Fatal("lost busy batch")
		}
		p.admitErr = &admission.BusyError{}
		l.emit("b")
		advance(s, 10*time.Minute)
		p.admitErr = nil
		s.Idle()
		synctest.Wait()
		if !s.Pending("a") || p.admits != 6 {
			t.Fatalf("expired: %+v", p)
		}
		s.Wake("a")
		synctest.Wait()
		if s.Pending("a") || !slices.Equal(p.dirty, []string{"b"}) {
			t.Fatal("lost expired batch")
		}
	})
}

func TestBusyBatchPreservesNewWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l, s, cancel := watching(t, library.StorageSSD)
		defer cancel()
		_, finish := s.Manual("a")
		finish(nil)
		before := p.notifications
		p.scanErr = inventory.NewError(inventory.ErrKindConflict, "SCAN_IN_PROGRESS", "busy", nil)
		p.onScan = func() {
			time.Sleep(6 * time.Second)
			l.emit("B")
			time.Sleep(time.Second)
		}
		l.emit("A")
		s.DelayCallback("a", false, 10*time.Minute-time.Second)
		advance(s, 10*time.Minute+6*time.Second)
		if p.scans != 1 || p.releases != 1 || !s.Pending("a") || p.notifications == before {
			t.Fatalf("expired busy batch: %+v", p)
		}
		p.onScan, p.scanErr = nil, nil
		advance(s, 58*time.Second)
		if p.admits != 1 {
			t.Fatal("retried before B's quiet deadline")
		}
		advance(s, time.Second)
		slices.Sort(p.dirty)
		if p.scans != 2 || !slices.Equal(p.dirty, []string{"A", "B"}) || s.Pending("a") {
			t.Fatalf("lost new window or dirty directories: %+v", p)
		}
	})
}

func TestWatchStartupFailure(t *testing.T) {
	for reason, failure := range map[string]error{
		"watch_unavailable": errors.New("unsupported"),
		"watch_limit":       autoscan.ErrLimit,
	} {
		t.Run(reason, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := &ports{
					lib: &library.Library{
						ID: "a", RootPath: "/music", StorageClass: library.StorageHDD, AutoScan: true,
					},
					watch: func(context.Context, string, autoscan.WatchEvents) error { return failure },
				}
				s, cancel := start(t, p)
				defer cancel()
				s.Wake("a")
				synctest.Wait()
				if pending, got := s.Status("a"); pending || got != reason {
					t.Errorf("after registration: %v %q", pending, got)
				}
				advance(s, time.Hour-time.Second)
				s.Wake("a")
				synctest.Wait()
				if p.scans != 1 {
					t.Errorf("early scans: %d", p.scans)
				}
				advance(s, time.Second)
				if !s.Pending("a") {
					t.Fatal("missing hourly catch-up")
				}
				s.Wake("a")
				synctest.Wait()
				if p.scans != 2 || s.Pending("a") {
					t.Fatal("failed to catch up")
				}
			})
		})
	}
}

func TestWatchLossAndShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l, s, cancel := watching(t, library.StorageHDD)
		defer cancel()
		_, finish := s.Manual("a")
		finish(nil)
		synctest.Wait()
		stale := l.events.Emit
		l.emit("old")
		dirty, finish := s.Manual("a")
		if !slices.Equal(dirty, []string{"old"}) {
			t.Fatal(dirty)
		}
		l.emit("new")
		finish(context.Canceled)
		l.fail <- autoscan.ErrOverflow
		advance(s, time.Hour)
		if pending, reason := s.Status("a"); !pending || reason != "watch_overflow" || p.admits != 0 {
			t.Fatal(pending, reason)
		}
		s.Wake("a")
		synctest.Wait()
		slices.Sort(p.dirty)
		if pending, reason := s.Status(
			"a",
		); pending || reason != "" || l.starts != 2 ||
			!slices.Equal(p.dirty, []string{"new", "old"}) {
			t.Fatal(pending, reason, p.dirty)
		}
		stale("stale", false)
		advance(s, time.Minute)
		if p.admits != 1 {
			t.Fatal("stale callback")
		}
		l.fail <- autoscan.ErrLimit
		synctest.Wait()
		if !s.Pending("a") {
			t.Fatal("lost live listener")
		}
		p.lib.AutoScan = false
		s.Reload("a", p.lib)
		p.lib.AutoScan = true
		s.Reload("a", p.lib)
		s.Wake("a")
		synctest.Wait()
		if pending, reason := s.Status("a"); pending || reason != "watch_limit" || l.starts != 2 {
			t.Fatal(pending, reason)
		}
		advance(s, time.Hour)
		if !s.Pending("a") {
			t.Fatal("re-enabled limited library never became pending")
		}
		p.lib.Remote = true
		s.Reload("a", p.lib)
		if _, reason := s.Status("a"); reason != "" {
			t.Fatal(reason)
		}
		p.lib.Remote = false
		s.Reload("a", p.lib)
		if _, reason := s.Status("a"); reason != "watch_limit" {
			t.Fatal(reason)
		}
		cancel()
		<-s.Done()
		s, stop := start(t, p)
		defer stop()
		s.Wake("a")
		synctest.Wait()
		l.emit("late")
		stop()
		<-s.Done()
		advance(s, time.Hour)
		if l.starts != 3 || l.stops != 3 || p.admits != 3 {
			t.Fatalf("shutdown: %+v %+v", l, p)
		}
	})
}

func TestLossDuringScan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l, s, cancel := watching(t, library.StorageSSD)
		defer cancel()
		_, finish := s.Manual("a")
		l.fail <- errors.New("unmounted")
		synctest.Wait()
		finish(nil)
		advance(s, 10*time.Minute)
		if pending, reason := s.Status(
			"a",
		); !pending || reason != "watch_unavailable" || l.starts != 1 ||
			p.admits != 0 {
			t.Fatal(pending, reason)
		}
	})
}

func TestIdleDuringAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l, s, cancel := watching(t, library.StorageSSD)
		defer cancel()
		p.onAdmit = func() {
			if p.admits == 1 {
				p.admitErr = &admission.BusyError{}
				s.Idle()
			} else {
				p.admitErr = nil
			}
		}
		l.emit("one")
		advance(s, time.Minute)
		if p.admits != 2 || p.scans != 1 {
			t.Fatalf("lost idle: %+v", p)
		}
	})
}

func TestMissedChangeDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l, s, cancel := watching(t, library.StorageHDD)
		defer cancel()
		p.scanErr = context.Canceled
		s.Wake("a")
		synctest.Wait()
		if l.starts != 0 {
			t.Fatal("registered after failed scan")
		}
		p.scanErr = nil
		s.Wake("a")
		synctest.Wait()
		l.emit("late")
		wall := *autoscan.WallNow
		defer func() { *autoscan.WallNow = wall }()
		*autoscan.WallNow = func() time.Time { return wall().Add(time.Hour) }
		advance(s, time.Minute)
		if p.admits != 2 || !s.Pending("a") {
			t.Fatal("replayed late timer")
		}
		l.emit("fresh")
		s.Wake("a")
		advance(s, time.Minute)
		slices.Sort(p.dirty)
		if p.admits != 3 || !slices.Equal(p.dirty, []string{"fresh", "late"}) {
			t.Fatal(p.admits, p.dirty)
		}
	})
}

func TestHourlyChangeAndRemoteSwitch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l, s, cancel := watching(t, library.StorageSSD)
		defer cancel()
		advance(s, 59*time.Minute)
		l.emit("album")
		advance(s, time.Minute)
		if p.admits != 1 || !slices.Equal(p.dirty, []string{"album"}) {
			t.Fatal(p.admits, p.dirty)
		}
		l.emit("next")
		p.lib.Remote = true
		s.Reload("a", p.lib)
		advance(s, 2*time.Hour)
		if p.admits != 1 || !s.Pending("a") || l.stops != 1 {
			t.Fatal(p.admits, l.stops)
		}
		s.Wake("a")
		synctest.Wait()
		if !slices.Equal(p.dirty, []string{"next"}) || l.starts != 1 {
			t.Fatal(p.dirty, l.starts)
		}
	})
}

func TestSyncDirectoriesAfterCoveredScan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l, s, cancel := watching(t, library.StorageHDD)
		defer cancel()
		s.Wake("a")
		synctest.Wait()
		syncDirs := l.events.SyncDirs
		l.emit("ordinary")
		p.onScan = func() { l.events.Emit("new", true) }
		advance(s, time.Minute)
		if len(syncDirs) != 0 {
			t.Fatal("ordinary write refreshed inventory for an uncovered change")
		}
		p.onScan = nil
		p.scanErr = context.Canceled
		advance(s, time.Minute)
		p.scanErr = nil
		if len(syncDirs) != 0 {
			t.Fatal("failed scan refreshed inventory")
		}
		_, finish := s.Manual("a")
		l.events.Emit("next", true)
		finish(nil)
		if len(syncDirs) != 1 {
			t.Fatal("failed batch lost its directory change")
		}
		<-syncDirs
		l.events.Gap()
		if pending, reason := s.Status("a"); !pending || reason != "" {
			t.Fatal(pending, reason)
		}
		advance(s, time.Minute)
		if len(syncDirs) != 1 || s.Pending("a") || !slices.Equal(p.dirty, []string{"next"}) || l.starts != 1 {
			t.Fatal("gap dropped the next batch or restarted the listener")
		}
		<-syncDirs
		l.fail <- autoscan.ErrLimit
		synctest.Wait()
		if pending, reason := s.Status("a"); !pending || reason != "watch_limit" {
			t.Fatal(pending, reason)
		}
		s.Wake("a")
		synctest.Wait()
		if l.starts != 1 {
			t.Fatal("retried after hitting the limit")
		}
	})
}

func TestStartupInventorySync(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &listener{}
		inventoryDirs := []string{"A"}
		p := &ports{
			lib:   &library.Library{ID: "a", RootPath: "/music", AutoScan: true, StorageClass: library.StorageSSD},
			watch: l.watch,
			scope: fakeScope(inventoryDirs, nil),
		}
		s, cancel := start(t, p)
		defer cancel()
		synctest.Wait()
		watched := inventoryDirs
		p.onScan = func() {
			if p.selected == nil {
				inventoryDirs = []string{"A", "B"}
			}
		}
		l.emit("A")
		advance(s, time.Minute)
		select {
		case <-l.events.SyncDirs:
			watched = inventoryDirs
		default:
			t.Fatal("startup catch-up did not refresh the watch list")
		}
		if !slices.Contains(watched, "B") {
			t.Fatal("offline addition missing")
		}
		advance(s, 59*time.Minute)
		if len(l.events.SyncDirs) != 0 {
			t.Fatal("repeated startup sync")
		}
	})
}

func TestRemoteSwitchDuringBusyBatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l, s, cancel := watching(t, library.StorageSSD)
		defer cancel()
		_, finish := s.Manual("a")
		finish(nil)
		p.onScan = func() {
			p.lib.Remote = true
			s.Reload("a", p.lib)
		}
		p.scanErr = inventory.NewError(inventory.ErrKindConflict, "SCAN_IN_PROGRESS", "busy", nil)
		l.emit("A")
		advance(s, time.Minute)
		p.scanErr = nil
		p.onScan = nil
		advance(s, time.Minute)
		go s.Idle()
		synctest.Wait()
		advance(s, time.Hour)
		if p.admits != 1 || p.scans != 1 || !s.Pending("a") {
			t.Fatalf("remote change retried: %+v", p)
		}
		dirty, _ := s.Manual("a")
		if !slices.Equal(dirty, []string{"A"}) {
			t.Fatal(dirty)
		}
	})
}

func TestHourlyMergesChanges(t *testing.T) {
	for _, tc := range []struct {
		name       string
		remaining  time.Duration
		hourlyLast bool
	}{
		{"window still open", 30 * time.Second, false},
		{"hourly first", time.Minute, false},
		{"change first", time.Minute, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := &listener{}
				p := &ports{
					lib: &library.Library{
						ID:           "a",
						RootPath:     "/music",
						AutoScan:     true,
						StorageClass: library.StorageSSD,
					},
					watch: l.watch,
					scope: fakeScope([]string{"A"}, nil),
				}
				s, cancel := start(t, p)
				defer cancel()
				_, finish := s.Manual("a")
				finish(nil)
				advance(s, time.Hour-tc.remaining)
				l.emit("A")
				if tc.remaining == time.Minute {
					s.DelayCallback("a", tc.hourlyLast, time.Minute+time.Millisecond)
				}
				advance(s, tc.remaining)
				if p.scans != 1 || p.selected != nil || !slices.Equal(p.dirty, []string{"A"}) {
					t.Fatalf("expected one whole-library scan: %+v", p)
				}
				advance(s, time.Minute)
				if p.admits != 1 {
					t.Fatal("duplicate scan")
				}
			})
		})
	}
}

func TestCanceledListenerSkipsWatch(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	autoscan.RunWatch(ctx, func(context.Context, string, autoscan.WatchEvents) error {
		t.Error("started canceled watch")
		return nil
	})
}

func TestBusyBatchKeepsFirstDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l, s, cancel := watching(t, library.StorageSSD)
		defer cancel()
		p.scanErr = inventory.NewError(inventory.ErrKindConflict, "SCAN_IN_PROGRESS", "busy", nil)
		p.onScan = func() {
			time.Sleep(time.Second)
			l.emit("B")
			time.Sleep(time.Second)
		}
		for range 18 {
			l.emit("A")
			advance(s, 30*time.Second)
		}
		advance(s, 32*time.Second)
		p.onScan, p.scanErr = nil, nil
		advance(s, time.Second)
		s.Idle()
		advance(s, 26*time.Second)
		if p.scans != 1 {
			t.Fatal("retried before the original deadline")
		}
		advance(s, time.Second)
		slices.Sort(p.dirty)
		if p.scans != 2 || !slices.Equal(p.dirty, []string{"A", "B"}) {
			t.Fatalf("missed original deadline: %+v", p)
		}
	})
}

func TestWakeBeforeDelayedChangeTimer(t *testing.T) {
	for _, order := range []string{"wake", "idle then wake"} {
		t.Run(order, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, l, s, cancel := watching(t, library.StorageHDD)
				defer cancel()
				s.Wake("a")
				synctest.Wait()
				l.emit("late")
				advance(s, 10*time.Second)
				wall := *autoscan.WallNow
				defer func() { *autoscan.WallNow = wall }()
				*autoscan.WallNow = func() time.Time { return wall().Add(time.Hour) }
				if order == "idle then wake" {
					s.Idle()
					synctest.Wait()
					if !s.Pending("a") || p.admits != 1 {
						t.Fatal("idle should expire the window without scanning")
					}
				}
				s.Wake("a")
				synctest.Wait()
				if p.scans != 2 || s.Pending("a") || !slices.Equal(p.dirty, []string{"late"}) {
					t.Fatalf("missed wake: %+v", p)
				}
				advance(s, time.Minute)
				if p.admits != 2 {
					t.Fatal("replayed delayed timer")
				}
			})
		})
	}
}
