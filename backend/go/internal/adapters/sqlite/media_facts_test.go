package sqlite_test

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/inventory"
)

// stageFactsRow seeds one staging row. A merge clears its session's staging
// (scan_merge.go step 4), so a session's rows are all staged before the one
// merge that consumes them — staging row by row and merging each would have
// the full-root stale cleanup eat the earlier rows.
func stageFactsRow(
	t *testing.T,
	repo *sqlite.Repository,
	root, path, format string,
	size, mtime int64,
	sessionID string,
) {
	t.Helper()
	parent, name := splitTestPath(path)
	err := stageTestRows(
		repo,
		inventory.StagingEntry{
			SessionID:  sessionID,
			Path:       path,
			RootPath:   root,
			ParentPath: parent,
			Name:       name,
			IsDir:      false,
			Size:       size,
			Mtime:      mtime,
			Format:     format,
		},
	)
	if err != nil {
		t.Fatalf("seed staging: %v", err)
	}
}

// mergeFactsFixture stages one entry and merges its session in one step.
func mergeFactsFixture(
	t *testing.T,
	repo *sqlite.Repository,
	root, path, format string,
	size, mtime int64,
	sessionID string,
) {
	t.Helper()
	stageFactsRow(t, repo, root, path, format, size, mtime, sessionID)
	if err := repo.MergeStagingSimple(sessionID, root); err != nil {
		t.Fatalf("merge: %v", err)
	}
}

func TestMergePreservesMediaFactsWhenUnchanged(t *testing.T) {
	repo, err := sqlite.NewRepository(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatalf("create repo: %v", err)
	}
	defer repo.Close()

	now := time.Now().Unix()
	mergeFactsFixture(t, repo, "/music", "/music/cover.png", "image/png", 1024, now, "scan-1")

	adapter := sqlite.NewScanStaging(repo)
	if err := adapter.UpdateEntryMediaFacts([]inventory.MediaFactsUpdate{
		{Path: "/music/cover.png", Width: 1200, Height: 900},
	}); err != nil {
		t.Fatalf("update media facts: %v", err)
	}

	// The same file, scanned again: size and mtime unchanged, facts preserved.
	mergeFactsFixture(t, repo, "/music", "/music/cover.png", "image/png", 1024, now, "scan-2")

	var width, height sql.NullInt64
	{
		entry := inventoryEntry(t, repo, "/music/cover.png")
		width = sql.NullInt64{}
		if entry.Width != nil {
			width = sql.NullInt64{Int64: int64(*entry.Width), Valid: true}
		}
		height = sql.NullInt64{}
		if entry.Height != nil {
			height = sql.NullInt64{Int64: int64(*entry.Height), Valid: true}
		}
	}
	if !width.Valid || width.Int64 != 1200 || !height.Valid || height.Int64 != 900 {
		t.Errorf("expected preserved 1200x900, got %v x %v", width.Int64, height.Int64)
	}

	// A changed file clears them: the recorded facts describe old bytes.
	mergeFactsFixture(t, repo, "/music", "/music/cover.png", "image/png", 2048, now, "scan-3")
	{
		entry := inventoryEntry(t, repo, "/music/cover.png")
		width = sql.NullInt64{}
		if entry.Width != nil {
			width = sql.NullInt64{Int64: int64(*entry.Width), Valid: true}
		}
		height = sql.NullInt64{}
		if entry.Height != nil {
			height = sql.NullInt64{Int64: int64(*entry.Height), Valid: true}
		}
	}
	if width.Valid || height.Valid {
		t.Errorf("expected cleared facts after change, got %v x %v", width.Int64, height.Int64)
	}
}

func TestEntriesMissingMediaFactsAndWriteBack(t *testing.T) {
	repo, err := sqlite.NewRepository(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatalf("create repo: %v", err)
	}
	defer repo.Close()

	now := time.Now().Unix()
	stageFactsRow(t, repo, "/music", "/music/cover.png", "image/png", 10, now, "scan-1")
	stageFactsRow(t, repo, "/music", "/music/track.mp3", "audio/mpeg", 20, now, "scan-1")
	stageFactsRow(t, repo, "/music", "/music/readme.txt", "text/plain", 30, now, "scan-1")
	// No header decoder reads an icon: its dimensions stay unknown, unvisited.
	stageFactsRow(t, repo, "/music", "/music/folder.ico", "image/vnd.microsoft.icon", 35, now, "scan-1")
	if mergeErr := repo.MergeStagingSimple("scan-1", "/music"); mergeErr != nil {
		t.Fatal(mergeErr)
	}
	// Another root's row qualifies too: the pass spans the whole inventory.
	mergeFactsFixture(t, repo, "/other", "/other/other.wav", "audio/wav", 40, now, "scan-other")

	adapter := sqlite.NewScanStaging(repo)
	candidates, err := adapter.EntriesMissingMediaFacts("", "", 10)
	if err != nil {
		t.Fatalf("select candidates: %v", err)
	}
	if got := candidatePaths(candidates); got != "/music/cover.png /music/track.mp3 /other/other.wav" {
		t.Fatalf("expected every unmeasured media file in path order, got %q", got)
	}
	// The cursor pages: after a path, at most limit rows.
	page, err := adapter.EntriesMissingMediaFacts("", "/music/cover.png", 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := candidatePaths(page); got != "/music/track.mp3" {
		t.Errorf("expected the next candidate only, got %q", got)
	}
	// A root keeps an Automatic Scan's pass inside its library, cursor and all.
	scoped, err := adapter.EntriesMissingMediaFacts("/other", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := candidatePaths(scoped); got != "/other/other.wav" {
		t.Errorf("expected only the other root's candidate, got %q", got)
	}
	scoped, err = adapter.EntriesMissingMediaFacts("/music", "/music/cover.png", 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := candidatePaths(scoped); got != "/music/track.mp3" {
		t.Errorf("expected the root's next candidate only, got %q", got)
	}

	// The image is measured; the audio probe fails, which the pass records by
	// leaving it alone — unknown is a value, not an error.
	if updateErr := adapter.UpdateEntryMediaFacts([]inventory.MediaFactsUpdate{
		{Path: "/music/cover.png", Width: 800, Height: 600},
	}); updateErr != nil {
		t.Fatalf("update media facts: %v", updateErr)
	}

	remaining, err := adapter.EntriesMissingMediaFacts("", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := candidatePaths(remaining); got != "/music/track.mp3 /other/other.wav" {
		t.Errorf("expected only the unmeasured audio to remain, got %q", got)
	}

	// A zero duration stores NULL rather than 0: unmeasured is not zero
	// seconds. Each row writes the whole fact set of its kind — the
	// enrichment never mixes dimensions and duration in one row.
	if updateErr := adapter.UpdateEntryMediaFacts([]inventory.MediaFactsUpdate{
		{Path: "/music/track.mp3", DurationSec: 185.5},
	}); updateErr != nil {
		t.Fatal(updateErr)
	}
	var duration sql.NullFloat64
	{
		entry := inventoryEntry(t, repo, "/music/track.mp3")
		duration = sql.NullFloat64{}
		if entry.DurationSec != nil {
			duration = sql.NullFloat64{Float64: float64(*entry.DurationSec), Valid: true}
		}
	}
	if !duration.Valid || duration.Float64 != 185.5 {
		t.Errorf("expected duration 185.5, got %v", duration.Float64)
	}
}

func candidatePaths(candidates []inventory.MediaCandidate) string {
	paths := make([]string, len(candidates))
	for i, c := range candidates {
		paths[i] = c.Path
	}
	return strings.Join(paths, " ")
}

func TestEncodedAudioWaitsForItsBitrateAndKeepsKnownFacts(t *testing.T) {
	repo, err := sqlite.NewRepository(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatalf("create repo: %v", err)
	}
	defer repo.Close()

	now := time.Now().Unix()
	stageFactsRow(t, repo, "/music", "/music/a.mp3", "audio/mpeg", 10, now, "scan-1")
	stageFactsRow(t, repo, "/music", "/music/b.wav", "audio/wav", 20, now, "scan-1")
	if err = repo.MergeStagingSimple("scan-1", "/music"); err != nil {
		t.Fatal(err)
	}
	adapter := sqlite.NewScanStaging(repo)
	if err = adapter.UpdateEntryMediaFacts([]inventory.MediaFactsUpdate{
		{Path: "/music/a.mp3", DurationSec: 60},
		{Path: "/music/b.wav", DurationSec: 90},
	}); err != nil {
		t.Fatal(err)
	}

	// The MP3 still lacks the bitrate the planner compares; a WAV carries none.
	candidates, err := adapter.EntriesMissingMediaFacts("", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := candidatePaths(candidates); got != "/music/a.mp3" {
		t.Fatalf("expected only the MP3 awaiting its bitrate, got %q", got)
	}

	// A pass that measures only the bitrate keeps the duration it already had.
	if err := adapter.UpdateEntryMediaFacts([]inventory.MediaFactsUpdate{
		{Path: "/music/a.mp3", Bitrate: 320000},
	}); err != nil {
		t.Fatal(err)
	}
	var duration sql.NullFloat64
	var bitrate sql.NullInt64
	{
		entry := inventoryEntry(t, repo, "/music/a.mp3")
		duration = sql.NullFloat64{}
		if entry.DurationSec != nil {
			duration = sql.NullFloat64{Float64: float64(*entry.DurationSec), Valid: true}
		}
		bitrate = sql.NullInt64{}
		if entry.Bitrate != nil {
			bitrate = sql.NullInt64{Int64: int64(*entry.Bitrate), Valid: true}
		}
	}
	if duration.Float64 != 60 || bitrate.Int64 != 320000 {
		t.Errorf("facts = %v s, %v bps; want 60 s, 320000 bps", duration.Float64, bitrate.Int64)
	}
	if candidates, _ := adapter.EntriesMissingMediaFacts("", "", 10); len(candidates) != 0 {
		t.Errorf("nothing should remain, got %q", candidatePaths(candidates))
	}
}

func TestMediaFactsCountsSplitAtTheCursorPerLibrary(t *testing.T) {
	repo, err := sqlite.NewRepository(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatalf("create repo: %v", err)
	}
	defer repo.Close()
	music, err := repo.CreateLibrary("music", "/music")
	if err != nil {
		t.Fatal(err)
	}
	// "/music_old" shares a prefix with "/music" and must not count towards it.
	old, err := repo.CreateLibrary("old", "/music_old")
	if err != nil {
		t.Fatal(err)
	}
	if _, createErr := repo.CreateLibrary("empty", "/empty"); createErr != nil {
		t.Fatal(createErr)
	}
	for _, f := range []struct{ root, path string }{
		{"/music", "/music/a.png"}, {"/music", "/music/b.png"}, {"/music", "/music/c.png"},
		{"/music_old", "/music_old/a.png"},
	} {
		stageFactsRow(t, repo, f.root, f.path, "image/png", 1, 1, f.root)
	}
	for _, root := range []string{"/music", "/music_old"} {
		if mergeErr := repo.MergeStagingSimple(root, root); mergeErr != nil {
			t.Fatal(mergeErr)
		}
	}

	adapter := sqlite.NewScanStaging(repo)
	for _, tc := range []struct {
		root string
		want map[string]inventory.LibraryMediaCounts
	}{
		{"", map[string]inventory.LibraryMediaCounts{
			music.ID: {LibraryID: music.ID, Pending: 2, Unmeasurable: 1},
			old.ID:   {LibraryID: old.ID, Pending: 1},
		}},
		// A root-scoped pass will not visit the other library: none of it is pending.
		{"/music", map[string]inventory.LibraryMediaCounts{
			music.ID: {LibraryID: music.ID, Pending: 2, Unmeasurable: 1},
			old.ID:   {LibraryID: old.ID, Unmeasurable: 1},
		}},
	} {
		got, err := adapter.MediaFactsCounts(tc.root, "/music/a.png")
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(tc.want) {
			t.Fatalf("root %q: counts = %+v, want %+v (libraries with nothing missing are omitted)",
				tc.root, got, tc.want)
		}
		for _, c := range got {
			if c != tc.want[c.LibraryID] {
				t.Errorf("root %q: library %s counts = %+v, want %+v", tc.root, c.LibraryID, c, tc.want[c.LibraryID])
			}
		}
	}
}

func TestMediaFactsTupleCursor(t *testing.T) {
	repo, err := sqlite.NewRepository(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	lib, err := repo.CreateLibrary("library", "/")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/a/z.png", "/a b/a.png", "/a b/b.png"} {
		stageFactsRow(t, repo, "/", p, "image/png", 1, 1, "tuple")
	}
	if err := repo.MergeStagingSimple("tuple", "/"); err != nil {
		t.Fatal(err)
	}
	adapter := sqlite.NewScanStaging(repo)
	after := ""
	for _, want := range []string{"/a/z.png", "/a b/a.png", "/a b/b.png"} {
		page, err := adapter.EntriesMissingMediaFacts("", after, 1)
		if err != nil || len(page) != 1 || page[0].Path != want {
			t.Fatalf("after %q: %+v, %v; want %s", after, page, err, want)
		}
		after = page[0].Path
	}
	for _, tc := range []struct {
		cursor           string
		pending, unknown int
	}{{"", 3, 0}, {"/a/z.png", 2, 1}, {"\U0010FFFF", 0, 3}} {
		counts, err := adapter.MediaFactsCounts("", tc.cursor)
		if err != nil || len(counts) != 1 || counts[0].LibraryID != lib.ID || counts[0].Pending != tc.pending ||
			counts[0].Unmeasurable != tc.unknown {
			t.Fatalf("cursor %q: %+v, %v", tc.cursor, counts, err)
		}
	}
}
