package filesystem

import (
	"encoding/binary"
	"fmt"
	"io"
	"strings"
	"unicode/utf16"

	"github.com/Clementine33/preen/backend/internal/library/autoscan"
	"github.com/Clementine33/preen/backend/internal/librarypath"
)

// notifyHeader is the fixed part of FILE_NOTIFY_INFORMATION: NextEntryOffset,
// Action and FileNameLength, followed by the UTF-16 name. The layout is pure
// data, so it is parsed without a build tag and tested on every platform.
const notifyHeader = 12

// notifyModified is FILE_ACTION_MODIFIED.
const notifyModified = 3

// notifyFolders holds paths known to be folders because a record named
// something beneath them. Windows also reports such a folder as modified after
// its content changes; its parent would widen the scan beyond the changed work.
type notifyFolders map[string]struct{}

// redundant reports whether a record only repeats a change already signalled
// beneath path. Any other action on a known folder may put a file at a learned
// path, so it forgets them all; relearning costs at most one wider scan.
func (f notifyFolders) redundant(action uint32, path string) bool {
	_, known := f[path]
	if known && action != notifyModified {
		clear(f)
	}
	return known && action == notifyModified
}

// learn records dir and every folder above it.
func (f notifyFolders) learn(dir string) {
	for dir != "" {
		if _, known := f[dir]; known {
			return
		}
		f[dir] = struct{}{}
		dir = dir[:max(strings.LastIndexByte(dir, '/'), 0)]
	}
}

// parseNotifyRecords returns the library-relative parent directory ("" for the
// root) of every record in one ReadDirectoryChangesW completion. Every action
// marks its parent, so both rename ends are covered, except a redundant folder
// modification (see notifyFolders, which lives as long as the watch). An empty, truncated or
// malformed buffer is an overflow and yields no parents at all.
func parseNotifyRecords(root string, buf []byte, folders notifyFolders) ([]string, error) {
	if len(buf) == 0 {
		return nil, fmt.Errorf("%w: zero-byte completion", autoscan.ErrOverflow)
	}
	var parents []string
	for {
		if len(buf) < notifyHeader {
			return nil, fmt.Errorf("%w: %w", autoscan.ErrOverflow, io.ErrUnexpectedEOF)
		}
		next := binary.LittleEndian.Uint32(buf)
		size := binary.LittleEndian.Uint32(buf[8:])
		end := notifyHeader + uint64(size)
		if size == 0 || size%2 != 0 || end > uint64(len(buf)) ||
			(next != 0 && (uint64(next) < end || uint64(next) > uint64(len(buf)) || next%4 != 0)) {
			return nil, fmt.Errorf("%w: %w", autoscan.ErrOverflow, io.ErrUnexpectedEOF)
		}
		name := make([]uint16, size/2)
		for i := range name {
			name[i] = binary.LittleEndian.Uint16(buf[notifyHeader+2*i:])
		}
		parent, path, ok := notifyParent(root, name)
		if ok && !folders.redundant(binary.LittleEndian.Uint32(buf[4:]), path) {
			folders.learn(parent)
			parents = append(parents, parent)
		}
		if next == 0 {
			return parents, nil
		}
		buf = buf[next:]
	}
}

// notifyParent returns a record's parent and its own path. It mirrors the Linux listener: changes inside recovery or
// unaddressable directories are ignored, but an unaddressable entry still
// marks its addressable parent.
func notifyParent(root string, name []uint16) (parent, path string, ok bool) {
	cut := -1
	for i, unit := range name {
		if unit == '\\' {
			cut = i
		}
	}
	if cut >= 0 {
		decoded, valid := decodeUTF16(name[:cut])
		if !valid {
			return "", "", false
		}
		if parent, ok = librarypath.RelPath(strings.ReplaceAll(decoded, `\`, "/")); !ok {
			return "", "", false
		}
	}
	// Lenient decoding: an unpaired surrogate can never spell a recovery name.
	path = string(utf16.Decode(name[cut+1:]))
	if parent != "" {
		path = parent + "/" + path
	}
	if librarypath.IsRecoveryRelPath(root, path) {
		return "", "", false
	}
	return parent, path, true
}

// decodeUTF16 refuses unpaired surrogates, which utf16.Decode would replace.
func decodeUTF16(units []uint16) (string, bool) {
	for i := 0; i < len(units); i++ {
		if !utf16.IsSurrogate(rune(units[i])) {
			continue
		}
		if i+1 == len(units) || utf16.DecodeRune(rune(units[i]), rune(units[i+1])) == '�' {
			return "", false
		}
		i++
	}
	return string(utf16.Decode(units)), true
}
