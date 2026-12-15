package filesystem

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/Clementine33/preen/backend/internal/library/autoscan"
)

const notifyFilter = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
	windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE

const notifyBufferSize = 64 << 10

// Watch listens to a library's whole subtree through one root handle. The
// recursive watch covers new and moved-in directories itself, so neither the
// inventory nor SyncDirs refreshes are needed.
func Watch(_ func(context.Context, string) ([]string, error)) autoscan.Watch {
	return func(ctx context.Context, root string, events autoscan.WatchEvents) error {
		path, err := windows.UTF16PtrFromString(fixLongPath(root))
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		handle, err := windows.CreateFile(path, windows.FILE_LIST_DIRECTORY,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
			windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
		if err != nil {
			return err
		}
		event, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			_ = windows.CloseHandle(handle)
			return err
		}
		w := &windowsWatch{handle: handle, overlapped: windows.Overlapped{HEvent: event}}
		stop := context.AfterFunc(ctx, w.cancel)
		defer func() {
			stop()
			w.close()
		}()
		return w.read(ctx, root, events)
	}
}

type windowsWatch struct {
	mu         sync.Mutex // Keeps CancelIoEx off a closed handle.
	closed     bool
	handle     windows.Handle
	overlapped windows.Overlapped
	buf        [notifyBufferSize / 8]uint64 // DWORD-aligned, as ReadDirectoryChangesW requires.
}

func (w *windowsWatch) read(ctx context.Context, root string, events autoscan.WatchEvents) error {
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&w.buf[0])), notifyBufferSize)
	ready := events.Ready
	folders := notifyFolders{}
	for {
		if err := windows.ResetEvent(w.overlapped.HEvent); err != nil {
			return err
		}
		if err := windows.ReadDirectoryChanges(
			w.handle, &buf[0], notifyBufferSize, true, notifyFilter, nil, &w.overlapped, 0,
		); err != nil {
			return watchError(err)
		}
		// A cancellation that ran before this I/O was issued found nothing to cancel.
		if ctx.Err() != nil {
			w.cancel()
		}
		if ready != nil {
			ready()
			ready = nil
		}
		// Always wait, so the kernel is done with the buffer before it is released.
		var n uint32
		err := windows.GetOverlappedResult(w.handle, &w.overlapped, &n, true)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return watchError(err)
		}
		parents, err := parseNotifyRecords(root, buf[:n], folders)
		if err != nil {
			return err
		}
		for _, parent := range parents {
			events.Emit(parent, false)
		}
	}
}

func (w *windowsWatch) cancel() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed {
		_ = windows.CancelIoEx(w.handle, &w.overlapped)
	}
}

// close runs only after read returned, when no I/O is pending.
func (w *windowsWatch) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	_ = windows.CloseHandle(w.handle)
	_ = windows.CloseHandle(w.overlapped.HEvent)
}

// watchError maps a lost notification queue to an overflow; anything else,
// such as a removed root or denied access, leaves the watch unavailable.
func watchError(err error) error {
	if errors.Is(err, windows.ERROR_NOTIFY_ENUM_DIR) {
		return fmt.Errorf("%w: %w", autoscan.ErrOverflow, err)
	}
	return err
}
