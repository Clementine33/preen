package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/librarypath"
	"github.com/Clementine33/preen/backend/internal/works"
)

// ==================== Types ====================

// isUniqueConstraintError reports whether err is a SQLite UNIQUE constraint
// violation.
func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	errStr := strings.ToLower(err.Error())
	return strings.Contains(errStr, "constraint") && strings.Contains(errStr, "unique")
}

// ==================== Library CRUD ====================

// CreateLibrary inserts a new library. rootPath is stored as the cleaned
// canonical root (POSIX separators, lexical cleaning); uniqueness is enforced
// on the canonical identity key, so equivalent spellings (`/music/.`,
// `C:/Music` vs `c:/music`) conflict.
func (r *Repository) CreateLibrary(name, rootPath string) (*library.Library, error) {
	rootPath = librarypath.CleanRootPath(rootPath)
	rootPathKey := librarypath.RootPathKey(rootPath)
	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := time.Now().Format(timeFormat)
	id := uuid.NewString()
	_, err = tx.Exec(`
		INSERT INTO libraries (id, name, root_path, root_path_key, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, id, name, rootPath, rootPathKey, now, now)
	if err != nil {
		if isUniqueConstraintError(err) {
			return nil, library.ErrLibraryExists
		}
		return nil, err
	}
	if err := checkLibraryRootOverlap(tx, rootPath, id); err != nil {
		return nil, err
	}
	return commitLibrary(tx, id)
}

// Read before commit so a failed read cannot leave an unpublished edit.
func commitLibrary(tx *sql.Tx, id string) (*library.Library, error) {
	lib, err := readLibrary(tx.QueryRow(selectLibrary+" WHERE id = ?", id))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return lib, nil
}

// ListLibraries returns all libraries ordered by created_at (newest first).
func (r *Repository) ListLibraries() ([]*library.Library, error) {
	rows, err := r.db.Query(`
		SELECT id, name, root_path, created_at, updated_at, last_scan_at, last_scan_status, last_scan_error, storage_class,
		       intake_metadata_refresh, intake_rename, intake_enabled_at, remote, auto_scan
		FROM libraries ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var libraries []*library.Library
	for rows.Next() {
		lib, err := scanLibrary(rows)
		if err != nil {
			return nil, err
		}
		libraries = append(libraries, lib)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return libraries, nil
}

// selectLibrary is the column list scanLibrary decodes.
const selectLibrary = `SELECT id, name, root_path, created_at, updated_at, last_scan_at, last_scan_status, last_scan_error,
	storage_class, intake_metadata_refresh, intake_rename, intake_enabled_at, remote, auto_scan FROM libraries`

// GetLibrary retrieves a library by id.
func (r *Repository) GetLibrary(id string) (*library.Library, error) {
	return readLibrary(r.db.QueryRow(selectLibrary+" WHERE id = ?", id))
}

func readLibrary(row *sql.Row) (*library.Library, error) {
	lib, err := scanLibrary(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, library.ErrLibraryNotFound
		}
		return nil, err
	}
	return lib, nil
}

// UpdateLibrary reads the library row inside a write transaction, lets edit
// change it and writes the name, storage class, remote mark, automatic-scan
// switch and intake switches back, so
// the edit's rules judge the row that is written. The root is fixed at
// creation: paths stored under it (member paths, the inventory, copy bindings)
// are relative to it, so there is no rebinding. enabled_at is written in
// works.TimestampFormat so it compares as text with work_copies.created_at; the
// library row's own RFC3339Nano timestamps do not.
func (r *Repository) UpdateLibrary(id string, edit func(*library.Library) error) (*library.Library, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	lib, err := scanLibrary(tx.QueryRow(selectLibrary+" WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, library.ErrLibraryNotFound
	}
	if err != nil {
		return nil, err
	}
	if err = edit(lib); err != nil {
		return nil, err
	}
	var at any
	if lib.Intake.EnabledAt != nil {
		at = formatWorksTimestamp(*lib.Intake.EnabledAt)
	}
	if _, err = tx.Exec(
		`UPDATE libraries SET name = ?, storage_class = ?, remote = ?, auto_scan = ?, updated_at = ?,
		 intake_metadata_refresh = ?, intake_rename = ?, intake_enabled_at = ? WHERE id = ?`,
		lib.Name, lib.StorageClass, lib.Remote, lib.AutoScan, time.Now().Format(timeFormat),
		lib.Intake.MetadataRefresh, lib.Intake.Rename, at, id,
	); err != nil {
		return nil, err
	}
	return commitLibrary(tx, id)
}

// DeleteLibrary removes a library and retires its current record atomically.
// Retired payload is hidden immediately and removed by bounded cleanup; no
// orphaned record survives its library. Inventory and copy bindings are deleted
// synchronously. Media files and recovery directories are never touched.
//
// It fails with ErrGenerationInProgress while a record has a queued or running
// planning session and with ErrExecutionInProgress while one has a queued or
// running execution (the client cancels first), and with ErrLibraryNotFound
// when the library does not exist. The active-session checks happen inside the
// write transaction: claim/complete updates serialize on the same SQLite
// writer, so a delete that commits cannot race a session that would start
// against the deleted library.
func (r *Repository) DeleteLibrary(id string) error {
	write := func() error { return r.deleteLibrary(id) }
	if r.PlanRetirementGuard != nil {
		return r.PlanRetirementGuard(write)
	}
	return write()
}

func (r *Repository) deleteLibrary(id string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists int
	if countErr := tx.QueryRow("SELECT COUNT(*) FROM libraries WHERE id = ?", id).Scan(&exists); countErr != nil {
		return countErr
	}
	if exists == 0 {
		return library.ErrLibraryNotFound
	}

	var active int
	if countErr := tx.QueryRow(`
		SELECT COUNT(*) FROM plan_generations g
		JOIN worksets w ON w.id = g.workset_id
		WHERE w.library_id = ? AND g.status IN ('queued','running')
	`, id).Scan(&active); countErr != nil {
		return countErr
	}
	if active > 0 {
		return library.ErrGenerationInProgress
	}

	if countErr := tx.QueryRow(`
		SELECT COUNT(*) FROM plan_executions e
		JOIN worksets w ON w.id = e.workset_id
		WHERE w.library_id = ? AND e.status IN ('queued','running') AND e.plan_id IN (`+visiblePlanIDs+`)
	`, id).Scan(&active); countErr != nil {
		return countErr
	}
	if active > 0 {
		return library.ErrExecutionInProgress
	}

	current, err := currentWorksetTx(tx, id)
	if err != nil {
		return err
	}
	if current != nil {
		if err := retireWorksetTx(tx, current.ID); err != nil {
			return err
		}
	}
	// Deleting the library row would cascade its bindings away as well, but the
	// removal is explicit here so the rule reads plainly:
	// the bindings describe directories under this library and go with it. The
	// works and their personal data stay.
	if err := unbindLibraryCopies(tx, id); err != nil {
		return err
	}
	// The inventory of the root goes with the library;
	// no other library's scan would ever remove it.
	if _, err := tx.Exec(
		"DELETE FROM inventory_dirs WHERE root_path = (SELECT root_path FROM libraries WHERE id = ?)",
		id,
	); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM libraries WHERE id = ?", id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if current != nil && r.OnPlansRetired != nil {
		r.OnPlansRetired()
	}
	r.catalogChanged()
	return nil
}

// UpdateLibraryScanState records the outcome of a library scan.
func (r *Repository) UpdateLibraryScanState(id, status, errMsg string, finishedAt time.Time) error {
	_, err := r.db.Exec(`
		UPDATE libraries SET last_scan_status = ?, last_scan_error = ?, last_scan_at = ?
		WHERE id = ?
	`, status, errMsg, finishedAt.Format(timeFormat), id)
	return err
}

// scanLibrary decodes a library row from a row or rows-based scanner.
func scanLibrary(row interface{ Scan(...any) error }) (*library.Library, error) {
	var l library.Library
	var createdAtStr, updatedAtStr string
	var lastScanAt, intakeAt sql.NullString
	if err := row.Scan(
		&l.ID,
		&l.Name,
		&l.RootPath,
		&createdAtStr,
		&updatedAtStr,
		&lastScanAt,
		&l.LastScanStatus,
		&l.LastScanError,
		&l.StorageClass,
		&l.Intake.MetadataRefresh,
		&l.Intake.Rename,
		&intakeAt,
		&l.Remote,
		&l.AutoScan,
	); err != nil {
		return nil, err
	}
	l.CreatedAt = parseTimestamp(createdAtStr)
	l.UpdatedAt = parseTimestamp(updatedAtStr)
	if lastScanAt.Valid && lastScanAt.String != "" {
		t := parseTimestamp(lastScanAt.String)
		l.LastScanAt = &t
	}
	if intakeAt.Valid {
		if t, err := time.Parse(works.TimestampFormat, intakeAt.String); err == nil {
			l.Intake.EnabledAt = &t
		}
	}
	return &l, nil
}

// ==================== Overview listing ====================

var librarySubtreeFilesSQL = `FROM inventory_dirs sub JOIN inventory_files f ON f.dir_ref = sub.id
 WHERE sub.root_path = d.root_path AND ` + subtreeIncludingRootSQL("sub.path", "d.path")

// ListLibraryDirs returns the scanned work roots of a library root that
// the workbench overview shows: every directory the last scan saw, whether or
// not it holds audio, with the audio and file counts of its subtree. The
// recovery directories at every depth are not members and are left out. Order is
// by path, so the caller sees a stable listing.
//
// The listing comes from the scanned inventory rather than from the disk, so
// it describes exactly the state the rest of the workbench reads, and its
// identity is the library-relative path, which a rescan cannot change.
func (r *Repository) ListLibraryDirs(rootPath string) ([]*inventory.LibraryDir, error) {
	rootPath = librarypath.CleanRootPath(rootPath)
	rows, err := r.db.Query(`
		SELECT d.path, d.created_at,
		       (SELECT COUNT(*) `+librarySubtreeFilesSQL+` AND f.is_audio = 1) AS audio_count,
		       (SELECT COUNT(*) `+librarySubtreeFilesSQL+`) AS file_count
		FROM inventory_dirs d
		WHERE d.path != d.root_path
		  AND d.root_path = ? AND d.is_work_root = 1
		ORDER BY d.path
	`, rootPath)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	prefix := joinInventoryPath(rootPath, "")
	var out []*inventory.LibraryDir
	for rows.Next() {
		var d inventory.LibraryDir
		var addedAt sql.NullInt64
		if err := rows.Scan(&d.Path, &addedAt, &d.AudioFileCount, &d.FileCount); err != nil {
			return nil, err
		}
		if addedAt.Valid {
			d.AddedAt = time.Unix(addedAt.Int64, 0).UTC()
		}
		_, d.Name = splitInventoryPath(d.Path)
		d.RelPath = strings.TrimPrefix(librarypath.NormalizeToPOSIX(d.Path), prefix)
		if librarypath.IsRecoveryRelPath(rootPath, d.RelPath) {
			continue
		}
		out = append(out, &d)
	}
	return out, rows.Err()
}

// ListInventoryDirectories supplies absolute directory paths in parent-first order.
func (r *Repository) ListInventoryDirectories(ctx context.Context, root string) ([]string, error) {
	rows, err := r.db.QueryContext(
		ctx,
		"SELECT path FROM inventory_dirs WHERE root_path = ? AND path != root_path ORDER BY path",
		root,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var paths []string
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, rows.Err()
}

// ListLibraryWorkRoots returns the library-relative path of every scanned work
// root. It carries no subtree
// statistics: resolving a directory identity needs the identities only, not the
// counts the overview listing shows. Recovery directories at every depth are not
// members and are left out, exactly as in the overview listing.
func (r *Repository) ListLibraryWorkRoots(rootPath string) ([]string, error) {
	rootPath = librarypath.CleanRootPath(rootPath)
	rows, err := r.db.Query(`
		SELECT path
		FROM inventory_dirs
		WHERE path != root_path
		  AND root_path = ? AND is_work_root = 1
		ORDER BY path
	`, rootPath)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	prefix := joinInventoryPath(rootPath, "")
	var out []string
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		if librarypath.IsRecoveryRelPath(
			rootPath,
			strings.TrimPrefix(librarypath.NormalizeToPOSIX(path), prefix),
		) {
			continue
		}
		out = append(out, strings.TrimPrefix(librarypath.NormalizeToPOSIX(path), prefix))
	}
	return out, rows.Err()
}

// DirAudioCounts returns the subtree audio-file count of each requested
// library-relative directory, keyed by the relative path as given. A path the
// scanned inventory does not know as a directory of the library root is absent
// from the result — the caller resolves that absence as "not a member
// directory" rather than as the count zero.
func (r *Repository) DirAudioCounts(rootPath string, relPaths []string) (map[string]int, error) {
	out := make(map[string]int, len(relPaths))
	if len(relPaths) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(relPaths)+1)
	placeholders := make([]string, 0, len(relPaths))
	byPath := make(map[string]string, len(relPaths))
	for _, rel := range relPaths {
		if _, ok := byPath[rel]; ok {
			continue
		}
		abs := librarypath.JoinRel(rootPath, rel)
		byPath[abs] = rel
		args = append(args, abs)
		placeholders = append(placeholders, "?")
	}
	args = append(args, librarypath.CleanRootPath(rootPath))
	rows, err := r.db.Query(`
		SELECT d.path,
		       (SELECT COUNT(*) `+librarySubtreeFilesSQL+` AND f.is_audio = 1) AS audio_count
		FROM inventory_dirs d
		WHERE d.path IN (`+strings.Join(placeholders, ", ")+`) AND d.root_path = ?
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var abs string
		var count int
		if err := rows.Scan(&abs, &count); err != nil {
			return nil, err
		}
		if rel, ok := byPath[abs]; ok {
			out[rel] = count
		}
	}
	return out, rows.Err()
}
