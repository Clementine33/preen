package autoscan_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/library/autoscan"
)

type ports struct {
	lib                                    *library.Library
	admits, releases, scans, notifications int
	admitErr, scanErr                      error
	block                                  bool
}

func (p *ports) List() ([]*library.Library, error) { return []*library.Library{p.lib}, nil }
func (p *ports) Get(string) (*library.Library, error) {
	if p.lib == nil {
		return nil, library.ErrLibraryNotFound
	}
	return p.lib, nil
}
func (p *ports) AdmitLibraryScan(root string) (func(), error) {
	p.admits++
	if root != "/music" {
		panic("wrong root")
	}
	if p.admitErr != nil {
		return nil, p.admitErr
	}
	return func() { p.releases++ }, nil
}
func (p *ports) Scan(ctx context.Context, req inventory.Request, emit func(inventory.Event)) (inventory.Result, error) {
	p.scans++
	if req.Full || req.RootPath != "/music" || req.LibraryID != "a" || emit != nil || req.DirtyDirectories != nil {
		panic("expected ordinary whole-library scan without stream")
	}
	if p.block {
		<-ctx.Done()
		return inventory.Result{}, ctx.Err()
	}
	return inventory.Result{}, p.scanErr
}

func start(t *testing.T, p *ports) (*autoscan.Scheduler, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	s, err := autoscan.Start(ctx, p, p, func() { p.notifications++ })
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	return s, cancel
}

func TestCatchUp(t *testing.T) {
	for _, class := range []library.StorageClass{library.StorageHDD, library.StorageSSD} {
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
				s.Reload("a")
				s.ManualSuccess("a")()
				for i := 1; i <= 2; i++ {
					time.Sleep(59 * time.Minute)
					if s.Pending("a") {
						t.Fatal("pending too soon")
					}
					s.Wake("a")
					time.Sleep(time.Minute)
					if !s.Pending("a") || p.notifications != i || p.admits != i {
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
			s.Reload("a")
			manual := s.ManualSuccess("a")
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
			s.Reload("a")
			synctest.Wait()
			manual()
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
