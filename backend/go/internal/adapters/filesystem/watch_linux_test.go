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
	root, other := t.TempDir(), t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{root + "/a/b", root + "/Delete", other + "/outside"} {
		check(os.MkdirAll(dir, 0o700))
	}
	check(os.Symlink(other, root+"/link"))
	watch := Watch(func(context.Context, string) ([]string, error) {
		return []string{root + "/a", root + "/a/b", root + "/link/outside", root + "/Delete", root + "/gone"}, nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ready := make(chan struct{})
	done := make(chan error, 1)
	got := make(chan string, 64)
	go func() {
		done <- watch(ctx, root, func() { close(ready) }, func(dir string) {
			select {
			case got <- dir:
			case <-ctx.Done():
			}
		})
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
		if !errors.Is(err, os.ErrClosed) {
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
	if !errors.Is(events(record, "", nil, nil, nil), autoscan.ErrOverflow) {
		t.Fatal("missed overflow")
	}
	binary.NativeEndian.PutUint32(record[12:], 64)
	if !errors.Is(events(record, "", nil, nil, nil), io.ErrUnexpectedEOF) {
		t.Fatal("accepted truncated event")
	}
	for _, failure := range []error{unix.ENOSPC, unix.EMFILE, unix.ENFILE, unix.EACCES} {
		err := addDirectory(0, 0, "", nil, func(int, string, uint32) (int, error) { return -1, failure })
		if !errors.Is(err, failure) || errors.Is(err, autoscan.ErrLimit) != errors.Is(failure, unix.ENOSPC) {
			t.Fatal(err)
		}
	}
}
