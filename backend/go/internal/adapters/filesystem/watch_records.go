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

// parseNotifyRecords returns the library-relative parent directory ("" for the
// root) of every record in one ReadDirectoryChangesW completion. Every action
// marks its parent, so both rename ends are covered. An empty, truncated or
// malformed buffer is an overflow and yields no parents at all.
func parseNotifyRecords(root string, buf []byte) ([]string, error) {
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
		if parent, ok := notifyParent(root, name); ok {
			parents = append(parents, parent)
		}
		if next == 0 {
			return parents, nil
		}
		buf = buf[next:]
	}
}

// notifyParent mirrors the Linux listener: changes inside recovery or
// unaddressable directories are ignored, but an unaddressable entry still
// marks its addressable parent.
func notifyParent(root string, name []uint16) (string, bool) {
	cut := -1
	for i, unit := range name {
		if unit == '\\' {
			cut = i
		}
	}
	parent := ""
	if cut >= 0 {
		decoded, ok := decodeUTF16(name[:cut])
		if !ok {
			return "", false
		}
		if parent, ok = librarypath.RelPath(strings.ReplaceAll(decoded, `\`, "/")); !ok {
			return "", false
		}
	}
	// Lenient decoding: an unpaired surrogate can never spell a recovery name.
	full := string(utf16.Decode(name[cut+1:]))
	if parent != "" {
		full = parent + "/" + full
	}
	if librarypath.IsRecoveryRelPath(root, full) {
		return "", false
	}
	return parent, true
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
