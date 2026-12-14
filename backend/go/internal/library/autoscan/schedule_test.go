package autoscan_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/library/autoscan"
	"github.com/Clementine33/preen/backend/internal/library/scan"
)

type ports struct {
	enrolled, dispatches                   int
	entry                                  inventory.Service
	lib                                    *library.Library
	watch                                  autoscan.Watch
	scope                                  autoscan.Scope
	selected                               []string
	onRelease, onScan, onAdmit             func()
	dirty                                  []string
	admits, releases, scans, notifications int
	admitErr, scanErr                      error
	block                                  bool
	records, notifiedAtRecord              int
}

func (p *ports) List() ([]*library.Library, error) { return []*library.Library{p.lib}, nil }
func (p *ports) RecordScanState(id, status, message string, at time.Time) error {
	if id != p.lib.ID || at.IsZero() {
		panic("invalid scan state")
	}
	p.records++
	p.notifiedAtRecord = p.notifications
	p.lib.LastScanStatus, p.lib.LastScanError = status, message
	return nil
}
func (p *ports) AdmitLibraryScan(root string) (func(), error) {
	p.admits++
	if p.onAdmit != nil {
		p.onAdmit()
	}
	if root != "/music" {
		panic("wrong root")
	}
	if p.admitErr != nil {
		return nil, p.admitErr
	}
	return func() {
		p.releases++
		if p.onRelease != nil {
			p.onRelease()
		}
	}, nil
}
func (p *ports) Scan(ctx context.Context, req inventory.Request, emit func(inventory.Event)) (inventory.Result, error) {
	p.scans++
	p.dirty = req.DirtyDirectories
	p.selected = req.SelectedRoots
	if p.onScan != nil {
		p.onScan()
	}
	if req.Full || req.RootPath != "/music" || req.LibraryID != "a" || emit != nil ||
		!req.Automatic {
		panic("expected automatic whole-library scan without stream")
	}
	if p.entry != nil {
		return p.entry.Scan(ctx, req, emit)
	}
	if p.block {
		<-ctx.Done()
		return inventory.Result{}, ctx.Err()
	}
	return inventory.Result{IntakeEnrolled: p.enrolled}, p.scanErr
}

func start(t *testing.T, p *ports) (*autoscan.Scheduler, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	var mu sync.Mutex
	s, err := autoscan.Start(
		ctx,
		p,
		scan.New(p, func(string) { p.dispatches++ }),
		p.watch,
		p.scope,
		func() { mu.Lock(); p.notifications++; mu.Unlock() },
	)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	return s, cancel
}

func TestCatchUp(t *testing.T) {
	// Local SSD libraries also scan hourly; TestHourlyLocalSSD covers them.
	for _, class := range []library.StorageClass{library.StorageHDD} {
		t.Run(string(class), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				now := time.Now()
				p := &ports{
					lib: &library.Library{
						ID:           "a",
						RootPath:     "/music",
						StorageClass: class,
						AutoScan:     true,
						LastScanAt:   &now,
					},
				}
				s, cancel := start(t, p)
				defer cancel()
				time.Sleep(2 * time.Hour)
				if !s.Pending("a") || p.admits != 0 || p.scans != 0 || p.notifications != 0 {
					t.Fatalf("startup: %+v", p)
				}
				s.Wake("a")
				synctest.Wait()
				time.Sleep(2 * time.Hour)
				s.Wake("a")
				synctest.Wait()
				if s.Pending("a") || p.admits != 1 || p.scans != 1 || p.notifications != 1 {
					t.Fatalf("local: %+v", p)
				}
				p.lib.Remote = true
				s.Reload("a", p.lib)
				_, done := s.Manual("a")
				done(nil)
				for i := 1; i <= 2; i++ {
					time.Sleep(59 * time.Minute)
					if s.Pending("a") {
						t.Fatal("pending too soon")
					}
					s.Wake("a")
					time.Sleep(time.Minute)
					if !s.Pending("a") || p.notifications != i+1 || p.admits != i {
						t.Fatalf("remote expiry: %+v", p)
					}
					s.Wake("a")
					synctest.Wait()
					if s.Pending("a") || p.scans != i+1 {
						t.Fatalf("remote wake: %+v", p)
					}
				}
			})
		})
	}
}

func TestBusyAndFailedAttempts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &ports{lib: &library.Library{ID: "a", RootPath: "/music", AutoScan: true}}
		s, cancel := start(t, p)
		defer cancel()
		for _, code := range []string{"BUSY", "EXECUTION_IN_PROGRESS", "GENERATION_IN_PROGRESS", "SCAN_IN_PROGRESS"} {
			p.admitErr = inventory.NewError(inventory.ErrKindConflict, code, "busy", nil)
			if code == "BUSY" {
				p.admitErr = &admission.BusyError{}
			}
			s.Wake("a")
			synctest.Wait()
			if !s.Pending("a") || p.scans != 0 || p.notifications != 0 {
				t.Fatalf("%s: %+v", code, p)
			}
		}
		p.scanErr, p.admitErr = p.admitErr, nil
		s.Wake("a")
		synctest.Wait()
		if !s.Pending("a") || p.admits != 5 || p.releases != 1 || p.notifications != 0 {
			t.Fatalf("session conflict: %+v", p)
		}
		for i, err := range []error{errors.New("disk"), context.Canceled} {
			p.scanErr = err
			s.Wake("a")
			synctest.Wait()
			if !s.Pending("a") || p.notifications != i+1 || p.releases != i+2 {
				t.Fatalf("failure: %+v", p)
			}
		}
	})
}

func TestReloadAndShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lib := &library.Library{ID: "a", RootPath: "/music"}
		p := &ports{lib: lib, block: true}
		s, cancel := start(t, p)
		defer cancel()
		for i := range 3 {
			s.Wake("a")
			synctest.Wait()
			if s.Pending("a") || p.admits != i {
				t.Fatalf("disabled: %+v", p)
			}
			lib.AutoScan = true
			p.lib = lib
			s.Reload("a", p.lib)
			_, manual := s.Manual("a")
			s.Wake("a")
			synctest.Wait()
			s.Wake("a")
			synctest.Wait()
			if !s.Pending("a") || p.scans != i+1 {
				t.Fatalf("in flight: %+v", p)
			}
			switch i {
			case 0:
				lib.AutoScan = false
			case 1:
				p.lib = nil
			case 2:
				cancel()
				<-s.Done()
			}
			s.Reload("a", p.lib)
			synctest.Wait()
			manual(nil)
			if s.Pending("a") || p.releases != i+1 || p.notifications != i+1 {
				t.Fatalf("stop: %+v", p)
			}
		}
		s.Wake("a")
		synctest.Wait()
		if p.admits != 3 {
			t.Fatal("wake after shutdown")
		}
	})
}

// advance passes the test's fake-port accesses to timer goroutines through the
// scheduler lock, then moves the virtual clock.
func advance(s *autoscan.Scheduler, d time.Duration) {
	s.Pending("a")
	time.Sleep(d)
	synctest.Wait()
}

func TestHourlyLocalSSD(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &ports{lib: &library.Library{
			ID:           "a",
			RootPath:     "/music",
			StorageClass: library.StorageSSD,
			AutoScan:     true,
		}}
		s, cancel := start(t, p)
		defer cancel()
		s.Wake("a")
		synctest.Wait()
		p.admitErr = &admission.BusyError{}
		advance(s, 59*time.Minute)
		if p.admits != 0 {
			t.Fatalf("59 min: %+v", p)
		}
		advance(s, time.Minute)
		if !s.Pending("a") || p.admits != 1 || p.scans != 0 {
			t.Fatalf("busy tick: %+v", p)
		}
		p.admitErr = nil
		advance(s, 59*time.Minute)
		if p.admits != 1 {
			t.Fatalf("missed tick made up: %+v", p)
		}
		for i := 1; i <= 3; i++ {
			advance(s, time.Hour)
			if s.Pending("a") || p.scans != i || p.notifications != i {
				t.Fatalf("tick %d: %+v", i, p)
			}
		}
		p.admitErr = &admission.BusyError{}
		advance(s, time.Minute)
		s.Idle()
		synctest.Wait()
		if s.Pending("a") || p.admits != 5 || p.scans != 3 {
			t.Fatalf("busy tick changed clean state: %+v", p)
		}
	})
}

func TestReloadStopsLocalSSDWork(t *testing.T) {
	for _, change := range []string{"disable", "delete", "remote", "hdd"} {
		t.Run(change, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, l, s, cancel := watching(t, library.StorageSSD)
				defer cancel()
				l.emit("A")
				switch change {
				case "disable":
					p.lib.AutoScan = false
				case "delete":
					p.lib = nil
				case "remote":
					p.lib.Remote = true
				case "hdd":
					p.lib.StorageClass = library.StorageHDD
				}
				s.Reload("a", p.lib)
				l.emit("stale")
				advance(s, 2*time.Hour)
				if p.admits != 0 || p.scans != 0 || l.starts != 1 || l.stops != 1 {
					t.Fatalf("unexpected work: %+v, listener %+v", p, l)
				}
				if change == "remote" || change == "hdd" {
					dirty, _ := s.Manual("a")
					if !s.Pending("a") || !slices.Equal(dirty, []string{"A"}) {
						t.Fatal(dirty)
					}
				}
			})
		})
	}
}

func TestNoTimerForRemoteOrHDD(t *testing.T) {
	for _, lib := range []library.Library{
		{StorageClass: library.StorageSSD, Remote: true},
		{StorageClass: library.StorageHDD},
		{StorageClass: library.StorageHDD, Remote: true},
	} {
		synctest.Test(t, func(t *testing.T) {
			lib.ID, lib.RootPath, lib.AutoScan = "a", "/music", true
			p := &ports{lib: &lib}
			s, cancel := start(t, p)
			defer cancel()
			advance(s, 24*time.Hour)
			if p.admits != 0 {
				t.Fatalf("%+v: %+v", lib, p)
			}
		})
	}
}

func TestHourlyReloadLateTickAndShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lib := &library.Library{ID: "a", RootPath: "/music", StorageClass: library.StorageHDD, AutoScan: true}
		p := &ports{lib: lib}
		s, cancel := start(t, p)
		defer cancel()
		advance(s, 2*time.Hour)
		lib.StorageClass = library.StorageSSD
		s.Reload("a", p.lib)
		advance(s, 30*time.Minute)
		s.Reload("a", p.lib) // unchanged combination keeps the hour
		advance(s, 29*time.Minute)
		if p.admits != 0 {
			t.Fatalf("hdd to ssd early: %+v", p)
		}
		advance(s, time.Minute)
		if p.scans != 1 {
			t.Fatalf("hdd to ssd: %+v", p)
		}

		// Suspend: the wall clock runs on two hours while timers stand still.
		wall := *autoscan.WallNow
		defer func() { *autoscan.WallNow = wall }()
		advance(s, 30*time.Minute)
		*autoscan.WallNow = func() time.Time { return wall().Add(2 * time.Hour) }
		advance(s, 30*time.Minute)
		if p.admits != 1 {
			t.Fatalf("late tick: %+v", p)
		}
		advance(s, time.Hour)
		if p.scans != 2 {
			t.Fatalf("after late tick: %+v", p)
		}

		lib.Remote = true
		s.Reload("a", p.lib)
		advance(s, 5*time.Hour)
		if p.admits != 2 {
			t.Fatalf("ssd to remote: %+v", p)
		}
		lib.Remote, p.block = false, true
		s.Reload("a", p.lib)
		advance(s, time.Hour)
		lib.StorageClass = library.StorageHDD
		s.Reload("a", p.lib)
		advance(s, 5*time.Hour)
		if p.admits != 3 || p.releases != 2 {
			t.Fatalf("switch during scan: %+v", p)
		}
		lib.StorageClass = library.StorageSSD
		s.Reload("a", p.lib)
		cancel()
		<-s.Done()
		advance(s, 5*time.Hour)
		if p.admits != 3 || p.releases != 3 {
			t.Fatalf("shutdown: %+v", p)
		}
	})
}

type blockingRootStore struct {
	inventory.Store

	started, release chan struct{}
}

func (s blockingRootStore) CheckScanRoot(string) error {
	close(s.started)
	<-s.release
	return nil
}

func TestChangeExpiresDuringInventoryRootCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l, s, cancel := watching(t, library.StorageSSD)
		defer cancel()
		_, finish := s.Manual("a")
		finish(nil)
		store := blockingRootStore{started: make(chan struct{}), release: make(chan struct{})}
		p.entry = inventory.NewService(nil, store, nil, p.RecordScanState)
		l.emit("A")
		<-store.started
		wall := *autoscan.WallNow
		defer func() { *autoscan.WallNow = wall }()
		*autoscan.WallNow = func() time.Time { return wall().Add(time.Hour) }
		close(store.release)
		synctest.Wait()
		dirty, _ := s.Manual("a")
		if p.lib.LastScanStatus != "canceled" || !s.Pending("a") || !slices.Equal(dirty, []string{"A"}) {
			t.Fatalf("expired before stat: status=%q dirty=%v", p.lib.LastScanStatus, dirty)
		}
	})
}

func TestEnrollmentAcrossAutomaticTriggers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l, s, cancel := watching(t, library.StorageHDD)
		defer cancel()
		p.enrolled = 1
		s.Wake("a")
		synctest.Wait()
		if p.dispatches != 1 {
			t.Fatal("catch-up missed enrollment")
		}
		p.lib.StorageClass = library.StorageSSD
		s.Reload("a", p.lib)
		advance(s, time.Hour)
		if p.dispatches != 2 {
			t.Fatal("hourly scan missed enrollment")
		}
		l.emit("")
		advance(s, time.Minute)
		if p.dispatches != 3 {
			t.Fatal("change scan missed enrollment")
		}
		// A write by intake itself is observed, but has no new ledger row.
		p.enrolled = 0
		l.emit("")
		advance(s, time.Minute)
		advance(s, time.Hour)
		if p.scans != 5 || p.dispatches != 3 {
			t.Fatalf("scans=%d dispatches=%d", p.scans, p.dispatches)
		}
	})
}
