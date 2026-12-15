package filesystem_test

import (
	"encoding/binary"
	"errors"
	"slices"
	"testing"
	"unicode/utf16"

	"github.com/Clementine33/preen/backend/internal/adapters/filesystem"
	"github.com/Clementine33/preen/backend/internal/library/autoscan"
)

// notifyRecords lays out FILE_NOTIFY_INFORMATION entries chained by offset.
func notifyRecords(names ...[]uint16) []byte {
	var buf []byte
	for i, name := range names {
		record := make([]byte, (12+2*len(name)+3)&^3)                  // DWORD-aligned like kernel records.
		binary.LittleEndian.PutUint32(record[8:], uint32(2*len(name))) //nolint:gosec // Test names are tiny.
		for j, unit := range name {
			binary.LittleEndian.PutUint16(record[12+2*j:], unit)
		}
		if i < len(names)-1 {
			binary.LittleEndian.PutUint32(record, uint32(len(record))) //nolint:gosec // Test records are tiny.
		}
		buf = append(buf, record...)
	}
	return buf
}

func units(s string) []uint16 { return utf16.Encode([]rune(s)) }

func TestWatchNotifyRecords(t *testing.T) {
	parents, err := filesystem.NotifyParserForTest(`C:\Music`)(notifyRecords(
		units(`a\b\song`),
		units(`旧\RJ1`), units(`新\分类\RJ1`), // Both ends of one rename.
		units(`song`),
		units(`Delete\RJ1`), units(`分类\delete`), units(`a\DELETE\x\song`),
		append(units(`a\`), 0xD800), // An unaddressable entry still marks its parent.
		append(units(`a\`), 0xDC00, '\\', 's'),
	))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a/b", "旧", "新/分类", "", "a"}; !slices.Equal(parents, want) {
		t.Fatalf("parents %q, want %q", parents, want)
	}
	parents, _ = filesystem.NotifyParserForTest("/music")(notifyRecords(units(`delete\x`)))
	if len(parents) != 1 {
		t.Fatal("POSIX roots compare recovery names case-sensitively", parents)
	}
}

// A folder's own modified record repeats the change beneath it, until the path
// stops being that folder.
func TestWatchNotifyFolderModification(t *testing.T) {
	parse := filesystem.NotifyParserForTest(`C:\Music`)
	const added, removed, modified, renamedOld = 1, 2, 3, 4
	for i, step := range []struct {
		action uint32
		path   string
		want   []string
	}{
		{modified, `artist\work`, []string{"artist"}}, // Not yet known to be a folder.
		{added, `artist\work\song`, []string{"artist/work"}},
		{modified, `artist\work`, nil},
		{modified, `artist`, nil},
		{modified, `artist\work\song`, []string{"artist/work"}},
		{removed, `artist\work`, []string{"artist"}},
		{added, `artist\work`, []string{"artist"}},
		{modified, `artist\work`, []string{"artist"}}, // Now a file of that name.
		{added, `artist\work2\cd\song`, []string{"artist/work2/cd"}},
		{renamedOld, `artist`, []string{""}},
		{modified, `artist\work2\cd`, []string{"artist/work2"}}, // Moved away with its parent.
	} {
		buf := notifyRecords(units(step.path))
		binary.LittleEndian.PutUint32(buf[4:], step.action)
		parents, err := parse(buf)
		if err != nil || !slices.Equal(parents, step.want) {
			t.Fatalf("step %d %s: parents %q, err %v, want %q", i, step.path, parents, err, step.want)
		}
	}
}

func TestWatchNotifyRecordsOverflow(t *testing.T) {
	valid := notifyRecords(units("a\\song"), units("b\\song"))
	badNext := slices.Clone(valid)
	binary.LittleEndian.PutUint32(badNext, uint32(len(valid)+4)) //nolint:gosec // Test records are tiny.
	shortNext := slices.Clone(valid)
	binary.LittleEndian.PutUint32(shortNext, 8)
	oddName := slices.Clone(valid)
	binary.LittleEndian.PutUint32(oddName[8:], 3)
	for name, buf := range map[string][]byte{
		"zero bytes":      nil,
		"partial header":  valid[:8],
		"truncated name":  valid[:14],
		"truncated chain": valid[:len(valid)-2],
		"next past end":   badNext,
		"next inside":     shortNext,
		"odd name length": oddName,
		"empty name":      make([]byte, 12),
	} {
		parents, err := filesystem.NotifyParserForTest(`C:\Music`)(buf)
		if !errors.Is(err, autoscan.ErrOverflow) || parents != nil {
			t.Errorf("%s: %q, %v", name, parents, err)
		}
	}
}
