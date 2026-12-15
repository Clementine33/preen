package filesystem_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/Clementine33/preen/backend/internal/adapters/filesystem"
	"github.com/Clementine33/preen/backend/internal/library/autoscan"
)

// startWindowsWatch returns a wait that collects signals until want arrives,
// and a stop that cancels the watch and returns its result. Records of one
// handle arrive in order, so a later signal is a barrier for negative checks.
func startWindowsWatch(t *testing.T, root string) (func(string) []string, func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	ready := make(chan struct{})
	signals := make(chan string, 256)
	finished := make(chan struct{})
	var result error
	go func() {
		defer close(finished)
		result = filesystem.Watch(nil)(ctx, root, autoscan.WatchEvents{
			Ready: func() { close(ready) },
			Emit: func(dir string, added bool) {
				if added {
					t.Error("recursive watch needs no registration refresh")
				}
				select {
				case signals <- dir:
				case <-ctx.Done():
				}
			},
		})
	}()
	stop := func() error {
		cancel()
		select {
		case <-finished:
			return result
		case <-time.After(10 * time.Second):
			return errors.New("pending read survived cancellation")
		}
	}
	// Runs before TempDir removal, so the root handle is closed by then.
	t.Cleanup(func() {
		if err := stop(); !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
	timeout := time.After(10 * time.Second)
	select {
	case <-ready:
	case <-finished:
		t.Fatal(result)
	case <-timeout:
		t.Fatal("watch did not start")
	}
	wait := func(want string) []string {
		t.Helper()
		var seen []string
		for {
			select {
			case dir := <-signals:
				if seen = append(seen, dir); dir == want {
					return seen
				}
			case <-finished:
				t.Fatal(result)
			case <-timeout:
				t.Fatalf("missing change in %q after %q", want, seen)
			}
		}
	}
	return wait, stop
}

func TestWindowsWatchSubtree(t *testing.T) {
	root := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{`a\b`, `专辑`, `Delete`, `from`, `to`} {
		check(os.MkdirAll(filepath.Join(root, dir), 0o700))
	}
	check(os.WriteFile(filepath.Join(root, `from\song`), nil, 0o600))
	wait, _ := startWindowsWatch(t, root)

	check(os.WriteFile(filepath.Join(root, `a\b\song`), []byte("track"), 0o600))
	wait("a/b")
	check(os.WriteFile(filepath.Join(root, `Delete\RJ1`), nil, 0o600))
	check(os.WriteFile(filepath.Join(root, `专辑\曲目.flac`), nil, 0o600))
	if slices.Contains(wait("专辑"), "Delete") {
		t.Fatal("recovery directory signalled")
	}
	check(os.Rename(filepath.Join(root, `from\song`), filepath.Join(root, `to\歌`)))
	wait("from")
	wait("to")
	// New directories are covered by the root handle without registration.
	check(os.MkdirAll(filepath.Join(root, `new\deep`), 0o700))
	check(os.WriteFile(filepath.Join(root, `new\deep\song`), nil, 0o600))
	wait("new/deep")
}

// A change inside a work must not signal the folder above it: that folder is
// outside every Work Root, so the scan would widen to the whole library.
func TestWindowsWatchFileChangeStaysInItsDirectory(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{`artist\work`, `end`} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	wait, _ := startWindowsWatch(t, root)
	song := filepath.Join(root, `artist\work\song`)
	for _, data := range []string{"track", "longer track"} {
		if err := os.WriteFile(song, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(song); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second) // The folder's own timestamp record may trail the file's.
	if err := os.WriteFile(filepath.Join(root, `end\marker`), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if seen := wait("end"); !slices.Contains(seen, "artist/work") || slices.Contains(seen, "artist") {
		t.Fatalf("signals = %q, want artist/work without artist", seen)
	}
}

func TestWindowsWatchLongPath(t *testing.T) {
	root := longDir(t)
	if err := os.Mkdir(filepath.Join(root, "work"), 0o700); err != nil {
		t.Fatal(err)
	}
	wait, _ := startWindowsWatch(t, root)
	if err := os.WriteFile(filepath.Join(root, `work\曲目`), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wait("work")
}

func TestWindowsWatchCancelReleasesHandle(t *testing.T) {
	root := t.TempDir()
	path, err := windows.UTF16PtrFromString(root)
	if err != nil {
		t.Fatal(err)
	}
	exclusive := func() error {
		handle, openErr := windows.CreateFile(path, windows.FILE_LIST_DIRECTORY, 0, nil,
			windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if openErr == nil {
			_ = windows.CloseHandle(handle)
		}
		return openErr
	}
	_, stop := startWindowsWatch(t, root)
	if err = exclusive(); !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatal("watch must hold the root open", err)
	}
	if err = stop(); !errors.Is(err, context.Canceled) {
		t.Fatal("aborted read reported as a fault", err)
	}
	if err = exclusive(); err != nil {
		t.Fatal("root handle leaked", err)
	}
}

func TestWindowsWatchErrorMapping(t *testing.T) {
	if !errors.Is(filesystem.WatchErrorForTest(windows.ERROR_NOTIFY_ENUM_DIR), autoscan.ErrOverflow) {
		t.Fatal("ENUM_DIR must be an overflow")
	}
	if errors.Is(filesystem.WatchErrorForTest(windows.ERROR_ACCESS_DENIED), autoscan.ErrOverflow) {
		t.Fatal("access denied must leave the watch unavailable")
	}
}
