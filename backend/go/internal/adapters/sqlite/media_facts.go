package sqlite

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/librarypath"
)

// missingMediaFacts is the candidate predicate shared by the pass and its
// counts, so what the status reports is exactly what the pass still visits.
// Images are the formats the prober has a header decoder for (media/probe.go);
// any other image keeps unknown dimensions without being retried.
const missingMediaFacts = `format IS NOT NULL
	AND ((format IN ('image/jpeg', 'image/png', 'image/gif', 'image/webp') AND (width IS NULL OR height IS NULL))
		OR (format LIKE 'audio/%' AND duration_sec IS NULL)
		OR (format IN ('audio/mpeg', 'audio/mp4', 'audio/aac', 'audio/opus') AND bitrate IS NULL))`

// EntriesMissingMediaFacts pages, in (directory path, filename) order after the cursor, through
// the inventory's files whose image dimensions, audio duration or encoded
// bitrate are still unknown (ADR 0013). The bitrate formats are the
// containers the planner's gate compares against a target. An empty root spans every root: the background pass resumes
// whatever an earlier pass, or an earlier process, left unmeasured; a root keeps
// an Automatic Scan's pass to files scanned under it (ADR 0022). The format
// filter keeps it to the two kinds a prober can measure; directory and file keys make
// the cursor an index walk while the port retains complete paths.
func (a *ScanStaging) EntriesMissingMediaFacts(root, after string, limit int) ([]inventory.MediaCandidate, error) {
	libraries, err := a.repo.ListLibraries()
	if err != nil {
		return nil, fmt.Errorf("load media storage classes: %w", err)
	}
	// A spelling-only root edit keeps inventory paths, so match canonical identities.
	classes := make(map[string]library.StorageClass, len(libraries))
	for _, lib := range libraries {
		classes[librarypath.RootPathKey(lib.RootPath)] = lib.StorageClass
	}
	dir, name := mediaFactsCursor(after)
	rows, err := a.repo.DB().Query(mediaFactsCandidatesSQL, dir, name, limit, root)
	if err != nil {
		return nil, fmt.Errorf("select media-fact candidates: %w", err)
	}
	defer rows.Close()

	var candidates []inventory.MediaCandidate
	for rows.Next() {
		var c inventory.MediaCandidate
		var root string
		if err := rows.Scan(&c.Path, &c.Format, &root); err != nil {
			return nil, fmt.Errorf("scan media-fact candidate: %w", err)
		}
		c.ProbeWorkers = classes[librarypath.RootPathKey(root)].MediaWorkers(runtime.NumCPU())
		candidates = append(candidates, c)
	}
	return candidates, rows.Err()
}

// MediaFactsCounts counts, per library, the files still missing media facts,
// split at the pass cursor in (directory path, filename) order: those after it
// are pending, those up to it were
// visited and stay unknown. A non-empty root is the running pass's scope: other
// libraries' files are not pending, as they read when the pass is idle. Entries belong to a library by the root they were
// scanned under, so no path pattern is involved. Libraries with nothing
// missing are absent.
func (a *ScanStaging) MediaFactsCounts(root, after string) ([]inventory.LibraryMediaCounts, error) {
	dir, name := mediaFactsCursor(after)
	rows, err := a.repo.DB().Query(mediaFactsCountsSQL, dir, name, root)
	if err != nil {
		return nil, fmt.Errorf("count media-fact candidates: %w", err)
	}
	defer rows.Close()

	var counts []inventory.LibraryMediaCounts
	for rows.Next() {
		var c inventory.LibraryMediaCounts
		if err := rows.Scan(&c.LibraryID, &c.Pending, &c.Unmeasurable); err != nil {
			return nil, fmt.Errorf("scan media-fact counts: %w", err)
		}
		counts = append(counts, c)
	}
	return counts, rows.Err()
}

// UpdateEntryMediaFacts writes measured facts onto inventory files in one transaction.
// A zero field is unmeasured and keeps the stored
// value: a pass that re-measures a file for its missing bitrate never erases a
// duration it failed to read this time. The merge is what clears facts, when
// the file changed.
func (a *ScanStaging) UpdateEntryMediaFacts(updates []inventory.MediaFactsUpdate) error {
	if len(updates) == 0 {
		return nil
	}

	tx, err := a.repo.DB().Begin()
	if err != nil {
		return fmt.Errorf("begin media-facts tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		UPDATE inventory_files
		SET width = COALESCE(?, width), height = COALESCE(?, height),
			duration_sec = COALESCE(?, duration_sec), bitrate = COALESCE(?, bitrate)
		WHERE dir_ref = (SELECT id FROM inventory_dirs WHERE path = ?) AND name = ?
	`)
	if err != nil {
		return fmt.Errorf("prepare media-facts update: %w", err)
	}
	defer stmt.Close()

	for _, u := range updates {
		width, height, duration, bitrate := any(nil), any(nil), any(nil), any(nil)
		if u.Width > 0 && u.Height > 0 {
			width, height = u.Width, u.Height
		}
		if u.DurationSec > 0 {
			duration = u.DurationSec
		}
		if u.Bitrate > 0 {
			bitrate = u.Bitrate
		}
		dir, name := splitInventoryPath(u.Path)
		if _, err := stmt.Exec(width, height, duration, bitrate, dir, name); err != nil {
			return fmt.Errorf("update media facts %q: %w", u.Path, err)
		}
	}

	return tx.Commit()
}

// Empty and end-of-pass cursors have no filename; compare their directory key directly.
func mediaFactsCursor(cursor string) (string, string) {
	if !strings.Contains(cursor, "/") {
		return cursor, ""
	}
	return splitInventoryPath(cursor)
}

var mediaFactsCandidatesSQL = `SELECT ` + joinInventoryPathSQL("d.path", "f.name") + `, f.format, d.root_path
 FROM inventory_dirs d CROSS JOIN inventory_files f
 WHERE d.path >= ?1 AND f.dir_ref = d.id AND (d.path, f.name) > (?1, ?2)
 AND (?4 = '' OR d.root_path = ?4)
 AND ` + missingMediaFacts + ` ORDER BY d.path, f.name LIMIT ?3`

// mediaFactsPendingSQL: a file the running pass (root ?3, "" for every root)
// will still visit after the cursor (?1, ?2).
const mediaFactsPendingSQL = `((?3 = '' OR d.root_path = ?3) AND (d.path, f.name) > (?1, ?2))`

const mediaFactsCountsSQL = `SELECT l.id,
 SUM(` + mediaFactsPendingSQL + `), SUM(NOT ` + mediaFactsPendingSQL + `)
 FROM inventory_dirs d CROSS JOIN inventory_files f JOIN libraries l ON l.root_path = d.root_path
 WHERE f.dir_ref = d.id AND ` + missingMediaFacts + ` GROUP BY l.id ORDER BY l.id`
