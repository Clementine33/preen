package autoscan_test

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Clementine33/preen/backend/internal/fileops"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/library/autoscan"
)

func fakeScope(roots []string, resolve error) autoscan.Scope {
	return autoscan.Scope{
		WorkRoots: func(string) ([]string, error) { return roots, nil },
		Resolve:   func(string, string) (string, error) { return "", resolve },
	}
}

func TestSelectedWorkRoots(t *testing.T) {
	works := []string{"音乐/RJ123456", "音乐/RJ2", "其他/RJ3"}
	tests := []struct {
		name, root string
		dirs, want []string
	}{
		{"nested once", "/music", []string{"音乐/RJ123456/disc", "音乐/RJ123456"}, []string{"音乐/RJ123456"}},
		{
			"several roots", "/music",
			[]string{"音乐/RJ123456/a", "音乐/RJ123456/b", "音乐/RJ2"}, []string{"音乐/RJ123456", "音乐/RJ2"},
		},
		{"move across works", "/music", []string{"音乐/RJ2/x", "其他/RJ3"}, []string{"其他/RJ3", "音乐/RJ2"}},
		{"same-name prefix sibling", "/music", []string{"音乐/RJ1234567/disc"}, nil},
		{"classification", "/music", []string{"音乐"}, nil},
		{"library root", "/music", []string{""}, nil},
		{"mixed", "/music", []string{"音乐/RJ123456/disc", "音乐"}, nil},
		{"move out of a work", "/music", []string{"音乐/RJ123456", "其他"}, nil},
		{"posix case-sensitive", "/music", []string{"音乐/rj123456/disc"}, nil},
		{"windows drive folds case", "C:/Music", []string{"音乐/rj123456/disc"}, []string{"音乐/RJ123456"}},
		{"unc folds case", "//server/share", []string{"音乐/rj2"}, []string{"音乐/RJ2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := fakeScope(works, nil).Selected(tt.root, tt.dirs)
			slices.Sort(got)
			if err != nil || !slices.Equal(got, tt.want) {
				t.Fatalf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
	t.Run("ambiguous identity", func(t *testing.T) {
		got, err := fakeScope([]string{"a/RJ1", "a/rj1"}, nil).Selected("C:/Music", []string{"a/RJ1"})
		if err != nil || got != nil {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("query failure", func(t *testing.T) {
		scope := autoscan.Scope{
			WorkRoots: func(string) ([]string, error) { return nil, errors.New("db") },
			Resolve:   func(string, string) (string, error) { return "", nil },
		}
		if got, err := scope.Selected("/music", []string{"音乐/RJ2"}); err != nil || got != nil {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("vanished root", func(t *testing.T) {
		missing := &fileops.PathError{Code: fileops.CodeMemberMissing}
		if got, err := fakeScope(works, missing).Selected("/music", []string{"音乐/RJ2"}); err != nil || got != nil {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("rejected root", func(t *testing.T) {
		link := &fileops.PathError{Code: fileops.CodeSymlink}
		if _, err := fakeScope(works, link).Selected("/music", []string{"音乐/RJ2"}); !errors.Is(err, link) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestChangeBatchScope(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &listener{fail: make(chan error)}
		p := &ports{
			lib:   &library.Library{ID: "a", RootPath: "/music", AutoScan: true, StorageClass: library.StorageSSD},
			watch: l.watch,
		}
		var rejected error
		p.scope = fakeScope([]string{"音乐/RJ1", "音乐/RJ2"}, nil)
		p.scope.Resolve = func(string, string) (string, error) { return "", rejected }
		s, cancel := start(t, p)
		defer cancel()
		synctest.Wait()
		l.emit("音乐/RJ1/disc")
		advance(s, time.Minute)
		if p.scans != 1 || p.selected != nil {
			t.Fatalf("pending batch must scan the whole library: %q", p.selected)
		}
		l.emit("音乐/RJ1/disc")
		l.emit("音乐/RJ2")
		advance(s, time.Minute)
		slices.Sort(p.selected)
		if p.scans != 2 || !slices.Equal(p.selected, []string{"音乐/RJ1", "音乐/RJ2"}) {
			t.Fatalf("selected %q", p.selected)
		}
		l.emit("音乐")
		advance(s, time.Minute)
		if p.scans != 3 || p.selected != nil {
			t.Fatalf("classification change selected %q", p.selected)
		}
		p.scanErr = errors.New("partial merge")
		l.emit("音乐/RJ1")
		l.emit("音乐/RJ2/x")
		advance(s, time.Minute)
		if p.scans != 4 || !s.Pending("a") {
			t.Fatal("failed selected scan cleared pending")
		}
		p.scanErr = nil
		advance(s, 56*time.Minute)
		slices.Sort(p.dirty)
		if p.scans != 5 || p.selected != nil || !slices.Equal(p.dirty, []string{"音乐/RJ1", "音乐/RJ2/x"}) {
			t.Fatalf("failure lost the batch: dirty %q selected %q", p.dirty, p.selected)
		}
		rejected = &fileops.PathError{Code: fileops.CodeSymlink, Message: "symbolic link"}
		before := p.notifications
		l.emit("音乐/RJ1")
		advance(s, time.Minute)
		if p.records != 1 || p.lib.LastScanStatus != "failed" ||
			p.lib.LastScanError != "Scan failed: "+rejected.Error() {
			t.Fatalf("unexpected scan state: %+v", p.lib)
		}
		if p.notifiedAtRecord != before || p.notifications != before+1 {
			t.Fatalf("failure not recorded before notification: %+v %+v", p, p.lib)
		}
		if p.scans != 5 || !s.Pending("a") {
			t.Fatalf("rejected root was scanned or hidden: %d %v %q", p.scans, s.Pending("a"), p.selected)
		}
	})
}

func TestConfigurationChangeDuringWorkRootQuery(t *testing.T) {
	for _, change := range []string{"disable", "remote", "gap", "expired"} {
		t.Run(change, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := &listener{}
				p := &ports{
					lib: &library.Library{
						ID: "a", RootPath: "/music", AutoScan: true, StorageClass: library.StorageSSD,
					},
					watch: l.watch,
				}
				started, release := make(chan struct{}), make(chan struct{})
				p.scope.WorkRoots = func(string) ([]string, error) {
					close(started)
					<-release
					return []string{"A"}, nil
				}
				p.scope.Resolve = func(string, string) (string, error) {
					t.Error("resolved stale batch")
					return "", nil
				}
				s, cancel := start(t, p)
				defer cancel()
				_, finish := s.Manual("a")
				finish(nil)
				synctest.Wait()
				l.emit("A")
				<-started
				switch change {
				case "disable":
					p.lib.AutoScan = false
				case "remote":
					p.lib.Remote = true
				case "expired":
					wall := *autoscan.WallNow
					defer func() { *autoscan.WallNow = wall }()
					*autoscan.WallNow = func() time.Time { return wall().Add(time.Hour) }
				case "gap":
					l.events.Gap()
				}
				s.Reload("a", p.lib)
				close(release)
				synctest.Wait()
				if p.scans != 0 || p.records != 0 || p.releases != 1 {
					t.Fatalf("stale attempt: %+v", p)
				}
				if change != "disable" {
					dirty, _ := s.Manual("a")
					if !s.Pending("a") || !slices.Equal(dirty, []string{"A"}) {
						t.Fatal(dirty)
					}
				}
			})
		})
	}
}
