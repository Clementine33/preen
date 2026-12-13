package sqlite_test

import (
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/librarypath"
)

// rewriteAfterScan scans a tree whose listed directories have an old mtime,
// then rewrites each file in place with a longer body, leaving those mtimes.
func rewriteAfterScan(t *testing.T, dirs []string, files ...string) *scanTree {
	t.Helper()
	f := newScanTree(t)
	for _, file := range files {
		f.write(file, "old")
	}
	old := time.Now().Add(-time.Hour).Unix()
	for _, dir := range dirs {
		setDirectoryMtime(t, f.root+"/"+dir, old)
	}
	f.scan()
	for _, file := range files {
		f.write(file, "rewritten longer audio")
	}
	return f
}

func (f *scanTree) size(rel string) int64 {
	f.t.Helper()
	return inventoryEntry(f.t, f.repo, f.root+"/"+rel).Size
}

func TestScanDirtyDirectoriesBypassReuse(t *testing.T) {
	tests := []struct {
		name          string
		dirty         string
		updated, kept string
	}{
		{"leaf work root", "RJ000001", "RJ000001/track.mp3", "RJ000002/track.mp3"},
		{"nonleaf direct files", "branch", "branch/track.mp3", "other/track.mp3"},
		{"library root", "", "track.mp3", "RJ000001/track.mp3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := rewriteAfterScan(t,
				[]string{".", "RJ000001", "RJ000002", "branch", "other"},
				"track.mp3", "RJ000001/track.mp3", "RJ000002/track.mp3",
				"branch/track.mp3", "branch/child/x.mp3", "other/track.mp3", "other/child/x.mp3")
			f.scan()
			if f.size(tt.updated) != 3 {
				t.Fatalf("ordinary scan reread %s", tt.updated)
			}
			f.scan(inventory.WithDirtyDirectories([]string{tt.dirty}))
			if got := f.size(tt.updated); got != 22 {
				t.Fatalf("dirty %q: %s size=%d, want reread", tt.dirty, tt.updated, got)
			}
			if got := f.size(tt.kept); got != 3 {
				t.Fatalf("dirty %q: clean %s size=%d, want reused", tt.dirty, tt.kept, got)
			}
		})
	}
}

func TestScanDirtyDirectoryKeysFollowLibraryPathCase(t *testing.T) {
	f := rewriteAfterScan(t, []string{"RJ000001"}, "RJ000001/track.mp3")
	f.scan(inventory.WithDirtyDirectories([]string{"rj000001"}))
	want := int64(3) // POSIX names are case-sensitive: a different key stays reused.
	if librarypath.IsWindowsCaseInsensitivePath(f.root) {
		want = 22
	}
	if got := f.size("RJ000001/track.mp3"); got != want {
		t.Fatalf("size=%d, want %d", got, want)
	}
}
