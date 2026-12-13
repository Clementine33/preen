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
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/Clementine33/preen/backend/internal/library/autoscan"
	"github.com/Clementine33/preen/backend/internal/librarypath"
)

const withdrawn = "/" // Never a relative directory.

const changes = unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO |
	unix.IN_MODIFY | unix.IN_CLOSE_WRITE | unix.IN_ATTRIB

// Watch registers only previously observed directories. No media lookup is
// needed once registration finishes.
func Watch(list func(context.Context, string) ([]string, error)) autoscan.Watch {
	return func(ctx context.Context, root string, ready func(), emit func(string)) error {
		fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
		if err != nil {
			return err
		}
		file := os.NewFile(uintptr(fd), "inotify")
		defer file.Close()
		dirs := make(map[uint32]string)
		if err = register(ctx, fd, root, dirs, list); err != nil {
			limit, _ := os.ReadFile("/proc/sys/fs/inotify/max_user_watches")
			return fmt.Errorf("registered=%d max_user_watches=%s: %w", len(dirs), bytes.TrimSpace(limit), err)
		}
		conn, err := file.SyscallConn()
		if err != nil {
			return err
		}
		stop := context.AfterFunc(ctx, func() { _ = file.Close() })
		defer stop()
		ready()
		remove := func(wd uint32) {
			_ = conn.Control(func(raw uintptr) { _, _ = unix.InotifyRmWatch(int(raw), wd) })
		}
		buf := make([]byte, 64<<10)
		for {
			n, err := file.Read(buf)
			if err != nil {
				return err
			}
			if err = events(buf[:n], root, dirs, remove, emit); err != nil {
				return fmt.Errorf("registered=%d: %w", len(dirs), err)
			}
		}
	}
}

func register(
	ctx context.Context,
	fd int,
	root string,
	dirs map[uint32]string,
	list func(context.Context, string) ([]string, error),
) error {
	base, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(base)
	if err = addDirectory(fd, base, "", dirs, unix.InotifyAddWatch); err != nil {
		return err
	}
	paths, err := list(ctx, root)
	if err != nil {
		return err
	}
	prefix := strings.TrimSuffix(root, "/") + "/"
	for _, path := range paths {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, ok := strings.CutPrefix(path, prefix)
		if !ok || !utf8.ValidString(rel) || librarypath.IsRecoveryRelPath(root, rel) {
			continue
		}
		if _, valid := librarypath.RelPath(rel); !valid {
			continue
		}
		// Pin the inode below the root even if an ancestor is replaced by a link.
		dir, err := unix.Openat2(base, rel, &unix.OpenHow{
			Flags:   unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC,
			Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS,
		})
		if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.ELOOP) {
			continue
		}
		if err != nil {
			return err
		}
		err = addDirectory(fd, dir, rel, dirs, unix.InotifyAddWatch)
		_ = unix.Close(dir)
		if err != nil {
			return err
		}
	}
	return nil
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
		return errors.New("invalid watch descriptor")
	}
	if _, exists := dirs[uint32(wd)]; exists {
		return errors.New("ambiguous watch descriptor")
	}
	dirs[uint32(wd)] = rel
	return nil
}

func events(buf []byte, root string, dirs map[uint32]string, remove func(uint32), emit func(string)) error {
	for len(buf) > 0 {
		if len(buf) < unix.SizeofInotifyEvent {
			return io.ErrUnexpectedEOF
		}
		wd := binary.NativeEndian.Uint32(buf)
		mask := binary.NativeEndian.Uint32(buf[4:])
		size := binary.NativeEndian.Uint32(buf[12:])
		buf = buf[unix.SizeofInotifyEvent:]
		if uint64(size) > uint64(len(buf)) {
			return io.ErrUnexpectedEOF
		}
		name, _, _ := bytes.Cut(buf[:size], []byte{0})
		buf = buf[size:]
		if mask&unix.IN_Q_OVERFLOW != 0 {
			return autoscan.ErrOverflow
		}
		rel, ok := dirs[wd]
		if !ok {
			return errors.New("unknown watch descriptor")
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
				return errors.New("unexpected watch removal")
			}
			if mask&unix.IN_DELETE_SELF != 0 {
				dirs[wd] = withdrawn
				continue
			}
			withdraw(dirs, rel, remove)
			continue
		}
		if mask&changes == 0 || len(name) == 0 {
			continue
		}
		if mask&unix.IN_ISDIR != 0 && utf8.Valid(name) && librarypath.IsRecoveryRelPath(root, string(name)) {
			continue
		}
		// Even an unaddressable child has an addressable parent.
		emit(rel)
	}
	return nil
}

// A moved subtree may now be outside the library. Ignore its queued events
// until each descriptor's final IN_IGNORED arrives.
func withdraw(dirs map[uint32]string, rel string, remove func(uint32)) {
	for key, path := range dirs {
		if path == rel || strings.HasPrefix(path, rel+"/") {
			dirs[key] = withdrawn
			remove(key)
		}
	}
}
