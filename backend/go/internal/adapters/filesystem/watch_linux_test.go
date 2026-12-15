//nolint:testpackage // Inject kernel records and add-watch errors without changing host limits.
package filesystem

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Clementine33/preen/backend/internal/library/autoscan"
)

func TestWatchLinux(t *testing.T) {
	root, other := t.TempDir()+"/linked", t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.Symlink(t.TempDir(), root))
	check(os.Symlink(other+"/outside", root+"/direct"))
	for _, dir := range []string{root + "/a/b", root + "/Delete", other + "/outside"} {
		check(os.MkdirAll(dir, 0o700))
	}
	check(os.Symlink(other, root+"/link"))
	watch := Watch(func(context.Context, string) ([]string, error) {
		return []string{
			root + "/a", root + "/a/b", root + "/direct", root + "/link/outside", root + "/Delete", root + "/gone",
		}, nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ready := make(chan struct{})
	done := make(chan error, 1)
	got := make(chan string, 64)
	go func() {
		done <- watch(ctx, root, autoscan.WatchEvents{Ready: func() { close(ready) }, Emit: func(dir string, _ bool) {
			select {
			case got <- dir:
			case <-ctx.Done():
			}
		}})
	}()
	timeout := time.After(5 * time.Second)
	select {
	case <-ready:
	case err := <-done:
		t.Fatal(err)
	case <-timeout:
		t.Fatal("registration timed out")
	}
	expect := func(want string) {
		t.Helper()
		select {
		case dir := <-got:
			if dir != want {
				t.Fatalf("got %q, want %q", dir, want)
			}
		case err := <-done:
			t.Fatal(err)
		case <-timeout:
			t.Fatalf("missing change in %q", want)
		}
	}
	// Use later events on this same queue as barriers for negative assertions.
	check(os.Mkdir(other+"/outside/escaped", 0o700))
	check(os.Mkdir(root+"/Delete/ignored", 0o700))
	check(os.Mkdir(root+"/a/b/new", 0o700))
	expect("a/b")
	check(os.Mkdir(root+"/a/b/new/unwatched", 0o700))
	check(os.Rename(root+"/a/b/new", root+"/moved"))
	expect("a/b")
	expect("")
	check(os.WriteFile(root+"/a/b/song", []byte("track"), 0o600))
	expect("a/b") // CREATE
	expect("a/b") // MODIFY
	expect("a/b") // CLOSE_WRITE
	_, err := os.ReadFile(root + "/a/b/song")
	check(err)
	check(os.Mkdir(root+"/\xff", 0o700))
	expect("")
	check(os.Rename(root+"/a", other+"/a"))
	expect("")
	check(os.Mkdir(other+"/a/b/gone", 0o700))
	check(os.Mkdir(root+"/end", 0o700))
	expect("")
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, os.ErrClosed) && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-timeout:
		t.Fatal("blocked read survived cancellation")
	}
}

func TestWatchKernelFailures(t *testing.T) {
	record := make([]byte, unix.SizeofInotifyEvent)
	binary.NativeEndian.PutUint32(record, ^uint32(0))
	binary.NativeEndian.PutUint32(record[4:], unix.IN_Q_OVERFLOW)
	if !errors.Is(new(linuxWatch).dispatch(record), autoscan.ErrOverflow) {
		t.Fatal("missed overflow")
	}
	binary.NativeEndian.PutUint32(record[4:], unix.IN_MODIFY)
	if !errors.Is(new(linuxWatch).dispatch(record), autoscan.ErrOverflow) {
		t.Fatal("unknown descriptor did not invalidate coverage")
	}
	binary.NativeEndian.PutUint32(record[12:], 64)
	if !errors.Is(new(linuxWatch).dispatch(record), io.ErrUnexpectedEOF) {
		t.Fatal("accepted truncated event")
	}
	for _, failure := range []error{unix.ENOSPC, unix.EMFILE, unix.ENFILE, unix.EACCES} {
		err := addDirectory(0, 0, "", nil, func(int, string, uint32) (int, error) { return -1, failure })
		if !errors.Is(err, failure) || errors.Is(err, autoscan.ErrLimit) != errors.Is(failure, unix.ENOSPC) {
			t.Fatal(err)
		}
	}
}

func startTreeWatch(t *testing.T, root string) (chan<- time.Time, func(...string), func(string)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	inventory := make(chan []string)
	refresh := make(chan time.Time, 4)
	signals := make(chan string, 64)
	done := make(chan error, 1)
	watch := Watch(func(ctx context.Context, _ string) ([]string, error) {
		select {
		case paths := <-inventory:
			return paths, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	go func() {
		done <- watch(ctx, root, autoscan.WatchEvents{
			SyncDirs: refresh,
			Ready:    func() { signals <- "ready" },
			Gap:      func() { signals <- "gap" },
			Emit: func(dir string, added bool) {
				if added {
					dir += "+"
				}
				signals <- dir
			},
		})
	}()
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-signals:
			if got != want {
				t.Fatalf("signal %q, want %q", got, want)
			}
		case err := <-done:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal("missing signal", want)
		}
	}
	supply := func(paths ...string) {
		t.Helper()
		select {
		case inventory <- paths:
		case err := <-done:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal("inventory timeout")
		}
	}
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, os.ErrClosed) && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		case <-time.After(time.Second):
			t.Error("watch did not stop")
		}
	})
	return refresh, supply, expect
}

func TestWatchNewTrees(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	refresh, supply, expect := startTreeWatch(t, root)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(dir string) {
		t.Helper()
		check(os.WriteFile(root+"/"+dir+"/song", nil, 0o600))
		expect(dir) // CREATE
		expect(dir) // CLOSE_WRITE
	}
	supply()
	expect("ready")
	check(os.Mkdir(root+"/new", 0o700))
	expect("+")
	// Simulate an observation older than the directory. Gap follows binding.
	refresh <- time.Unix(1, 0)
	check(os.MkdirAll(other+"/tree/deep", 0o700))
	check(os.Rename(other+"/tree", root+"/tree"))
	expect("+") // Still reading while the inventory lookup is blocked.
	supply(root + "/new")
	expect("gap")
	write("new")
	check(os.Symlink(other, root+"/link"))
	expect("")
	check(os.Mkdir(other+"/outside", 0o700))
	refresh <- time.Unix(1, 0)
	supply(root+"/link/outside", root+"/new", root+"/tree", root+"/tree/deep")
	expect("gap")
	check(os.WriteFile(other+"/outside/escaped", nil, 0o600))
	write("tree/deep")
	check(os.Rename(root+"/tree", other+"/old"))
	expect("")
	check(os.WriteFile(other+"/old/deep/song", []byte("outside"), 0o600))
	check(os.MkdirAll(other+"/tree/deep", 0o700))
	check(os.Rename(other+"/tree", root+"/tree"))
	expect("+")
	refresh <- time.Unix(1, 0)
	supply(root+"/new", root+"/tree", root+"/tree/deep")
	expect("gap")
	check(os.WriteFile(other+"/old/deep/song", nil, 0o600))
	write("tree/deep")
	check(os.Remove(root + "/tree/deep/song"))
	expect("tree/deep")
	check(os.Remove(root + "/tree/deep"))
	expect("tree")
	check(os.Mkdir(root+"/tree/deep", 0o700))
	expect("tree+")
	refresh <- time.Unix(1, 0)
	supply(root+"/tree", root+"/tree/deep")
	expect("gap")
	write("tree/deep")
}

func TestWatchSyncLimit(t *testing.T) {
	root := t.TempDir()
	base, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(base)
	if err = os.Symlink("new", root+"/existing"); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(root+"/new/child", 0o700); err != nil {
		t.Fatal(err)
	}
	w := linuxWatch{base: base, root: root, active: map[string]bool{"existing": true},
		add: func(int, string, uint32) (int, error) { return -1, unix.ENOSPC }}
	if changed, bindErr := w.register(t.Context(), "existing/child", time.Now()); !changed || bindErr != nil {
		t.Fatal("replaced ancestor must report a gap without binding", changed, bindErr)
	}
	err = w.syncDirs(t.Context(), []string{root + "/existing", root + "/new"}, time.Now())
	if !errors.Is(err, autoscan.ErrLimit) || !errors.Is(err, unix.ENOSPC) {
		t.Fatal(err)
	}
}

func TestWatchWithdrawScope(t *testing.T) {
	for _, mask := range []uint32{unix.IN_DELETE_SELF, unix.IN_MOVE_SELF} {
		// A matching prefix alone must not retire another descriptor on deletion.
		w := linuxWatch{
			fd:     -1,
			dirs:   map[uint32]string{1: "a", 2: "a/b"},
			active: map[string]bool{"a": true, "a/b": true},
		}
		record := make([]byte, unix.SizeofInotifyEvent)
		binary.NativeEndian.PutUint32(record, 1)
		binary.NativeEndian.PutUint32(record[4:], mask)
		if err := w.dispatch(record); err != nil {
			t.Fatal(err)
		}
		if w.active["a"] || w.dirs[1] != withdrawn {
			t.Fatal("descriptor still active")
		}
		moved := mask == unix.IN_MOVE_SELF
		if w.active["a/b"] == moved || (w.dirs[2] == withdrawn) != moved {
			t.Errorf("mask %x: %v %v", mask, w.active, w.dirs)
		}
		binary.NativeEndian.PutUint32(record[4:], unix.IN_IGNORED)
		if err := w.dispatch(record); err != nil {
			t.Fatal(err)
		}
		if _, ok := w.dirs[1]; ok {
			t.Fatal("ignored descriptor retained")
		}
	}
}
