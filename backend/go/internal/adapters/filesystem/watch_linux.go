package filesystem

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sys/unix"

	"github.com/Clementine33/preen/backend/internal/library/autoscan"
	"github.com/Clementine33/preen/backend/internal/librarypath"
)

const withdrawn = "/" // Never a relative directory.

const changes = unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO |
	unix.IN_MODIFY | unix.IN_CLOSE_WRITE | unix.IN_ATTRIB

type linuxWatch struct {
	mu       sync.Mutex // Serializes one registration with event dispatch and fd close.
	fd, base int
	root     string
	dirs     map[uint32]string
	active   map[string]bool
	add      func(int, string, uint32) (int, error)
	events   autoscan.WatchEvents
}

// Watch registers inventory directories beneath a pinned library root.
func Watch(list func(context.Context, string) ([]string, error)) autoscan.Watch {
	return func(ctx context.Context, root string, events autoscan.WatchEvents) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		base, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		if err != nil {
			return err
		}
		defer unix.Close(base)
		fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
		if err != nil {
			return err
		}
		file := os.NewFile(uintptr(fd), "inotify")
		defer file.Close()
		w := &linuxWatch{
			fd: fd, base: base, root: root, events: events,
			dirs: make(map[uint32]string), active: make(map[string]bool), add: unix.InotifyAddWatch,
		}
		group, ctx := errgroup.WithContext(ctx)
		stop := context.AfterFunc(ctx, func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			_ = file.Close()
		})
		defer stop()
		group.Go(func() error { return w.read(ctx, file) })
		group.Go(func() error { return w.follow(ctx, list) })
		err = group.Wait()
		limit, _ := os.ReadFile("/proc/sys/fs/inotify/max_user_watches")
		return fmt.Errorf("registered=%d max_user_watches=%s: %w", len(w.active), bytes.TrimSpace(limit), err)
	}
}

func (w *linuxWatch) read(ctx context.Context, file *os.File) error {
	buf := make([]byte, 64<<10)
	for {
		n, err := file.Read(buf)
		if err != nil {
			return err
		}
		w.mu.Lock()
		if ctx.Err() == nil {
			err = w.dispatch(buf[:n])
		}
		w.mu.Unlock()
		if err != nil {
			return err
		}
	}
}

func (w *linuxWatch) follow(ctx context.Context, list func(context.Context, string) ([]string, error)) error {
	events := w.events

	if _, err := w.register(ctx, "", time.Time{}); err != nil {
		return err
	}
	since := events.Since
	for {
		paths, err := list(ctx, w.root)
		if err != nil {
			return err
		}
		if err = w.syncDirs(ctx, paths, since); err != nil {
			return err
		}
		if events.Ready != nil {
			events.Ready()
			events.Ready = nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case since = <-events.SyncDirs:
		}
	}
}

func (w *linuxWatch) syncDirs(ctx context.Context, paths []string, since time.Time) error {
	prefix := strings.TrimSuffix(w.root, "/") + "/"
	gap := false
	for _, path := range paths {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, ok := strings.CutPrefix(path, prefix)
		if !ok || !utf8.ValidString(rel) || librarypath.IsRecoveryRelPath(w.root, rel) {
			continue
		}
		if _, valid := librarypath.RelPath(rel); !valid {
			continue
		}
		changed, err := w.register(ctx, rel, since)
		if err != nil {
			return err
		}
		gap = gap || changed
	}
	if gap {
		w.events.Gap()
	}
	return nil
}

func (w *linuxWatch) register(ctx context.Context, rel string, since time.Time) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if w.active[rel] {
		return false, nil
	}
	dir := w.base
	if rel != "" {
		// A withdrawn ancestor can no longer signal a move of this subtree.
		if i := strings.LastIndexByte(rel, '/'); i >= 0 && !w.active[rel[:i]] {
			return !since.IsZero(), nil
		}
		// Pin the inode below the root even if an ancestor is replaced by a link.
		var err error
		dir, err = unix.Openat2(w.base, rel, &unix.OpenHow{
			Flags:   unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC,
			Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS,
		})
		if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.ELOOP) {
			return !since.IsZero(), nil
		}
		if err != nil {
			return false, err
		}
		defer unix.Close(dir)
	}
	if err := addDirectory(w.fd, dir, rel, w.dirs, w.add); err != nil {
		return false, err
	}
	w.active[rel] = true
	if since.IsZero() {
		return false, nil
	}
	// Check after binding so a concurrent entry change is either signalled or
	// conservatively covered by catch-up, even within one inventory second.
	var stat unix.Stat_t
	if err := unix.Fstat(dir, &stat); err != nil {
		return false, err
	}
	return time.Unix(stat.Mtim.Unix()).After(since) || time.Unix(stat.Ctim.Unix()).After(since), nil
}

func addDirectory(fd, dir int, rel string, dirs map[uint32]string, add func(int, string, uint32) (int, error)) error {
	// The final dot keeps IN_DONT_FOLLOW on the pinned directory itself.
	wd, err := add(
		fd,
		fmt.Sprintf("/proc/self/fd/%d/.", dir),
		changes|unix.IN_MOVE_SELF|unix.IN_DELETE_SELF|unix.IN_ONLYDIR|unix.IN_DONT_FOLLOW,
	)
	if errors.Is(err, unix.ENOSPC) {
		return fmt.Errorf("%w: %w", autoscan.ErrLimit, err)
	}
	if err != nil {
		return err
	}
	if wd < 0 || wd > 1<<31-1 {
		return fmt.Errorf("%w: invalid watch descriptor", autoscan.ErrOverflow)
	}
	if _, exists := dirs[uint32(wd)]; exists {
		return fmt.Errorf("%w: ambiguous watch descriptor", autoscan.ErrOverflow)
	}
	dirs[uint32(wd)] = rel
	return nil
}

func (w *linuxWatch) dispatch(buf []byte) error {
	dirs := w.dirs
	for len(buf) > 0 {
		if len(buf) < unix.SizeofInotifyEvent {
			return fmt.Errorf("%w: %w", autoscan.ErrOverflow, io.ErrUnexpectedEOF)
		}
		wd := binary.NativeEndian.Uint32(buf)
		mask := binary.NativeEndian.Uint32(buf[4:])
		size := binary.NativeEndian.Uint32(buf[12:])
		buf = buf[unix.SizeofInotifyEvent:]
		if uint64(size) > uint64(len(buf)) {
			return fmt.Errorf("%w: %w", autoscan.ErrOverflow, io.ErrUnexpectedEOF)
		}
		name, _, _ := bytes.Cut(buf[:size], []byte{0})
		buf = buf[size:]
		if mask&unix.IN_Q_OVERFLOW != 0 {
			return autoscan.ErrOverflow
		}
		rel, ok := dirs[wd]
		if !ok {
			return fmt.Errorf("%w: unknown watch descriptor", autoscan.ErrOverflow)
		}
		if rel == withdrawn {
			if mask&unix.IN_IGNORED != 0 {
				delete(dirs, wd)
			}
			// Withdrawn descriptors may still have queued records before IN_IGNORED.
			continue
		}
		if mask&unix.IN_UNMOUNT != 0 {
			return errors.New("library unmounted")
		}
		if mask&(unix.IN_MOVE_SELF|unix.IN_DELETE_SELF|unix.IN_IGNORED) != 0 {
			if rel == "" {
				return errors.New("library root lost")
			}
			if mask&unix.IN_IGNORED != 0 {
				return fmt.Errorf("%w: unexpected watch removal", autoscan.ErrOverflow)
			}
			if mask&unix.IN_DELETE_SELF != 0 {
				// A deleted directory was empty. The kernel queues IN_IGNORED next.
				dirs[wd] = withdrawn
				delete(w.active, rel)
				continue
			}
			w.withdraw(rel)
			continue
		}
		if mask&changes == 0 || len(name) == 0 {
			continue
		}
		isDir := mask&unix.IN_ISDIR != 0
		if isDir && utf8.Valid(name) && librarypath.IsRecoveryRelPath(w.root, string(name)) {
			continue
		}
		if isDir && mask&(unix.IN_MOVED_FROM|unix.IN_DELETE) != 0 {
			child := string(name)
			if rel != "" {
				child = rel + "/" + child
			}
			w.withdraw(child)
		}
		// Even an unaddressable child has an addressable parent.
		w.events.Emit(rel, isDir && mask&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0)
	}
	return nil
}

// A moved subtree may now be outside the library. Ignore its queued events
// until each descriptor's final IN_IGNORED arrives.
func (w *linuxWatch) withdraw(rel string) {
	if !w.active[rel] {
		return
	}
	for key, path := range w.dirs {
		if path == rel || strings.HasPrefix(path, rel+"/") {
			w.dirs[key] = withdrawn
			delete(w.active, path)
			_, _ = unix.InotifyRmWatch(w.fd, key)
		}
	}
}
