package sqlite

import (
	"database/sql"
	"errors"
	"time"

	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/works"
)

// bindingSnapshot is a library's bindings as they were before a scan merge
// reconciled them: the directories that were bound and the works that had a copy.
type bindingSnapshot struct {
	paths map[string]struct{}
	works map[string]struct{}
}

// snapshotIntakeBindings returns the pre-merge bindings when the library has an
// intake switch on, and ok=false when it has none (nothing can enroll, so the
// merge need not look). enabledAt is the switch time new copies must follow.
func snapshotIntakeBindings(tx *sql.Tx, libraryID string) (snap bindingSnapshot, enabledAt string, ok bool, err error) {
	var at sql.NullString
	err = tx.QueryRow(`
		SELECT intake_enabled_at FROM libraries
		WHERE id = ? AND (intake_metadata_refresh = 1 OR intake_rename = 1)
	`, libraryID).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !at.Valid) {
		return snap, "", false, nil
	}
	if err != nil {
		return snap, "", false, err
	}
	snap = bindingSnapshot{paths: map[string]struct{}{}, works: map[string]struct{}{}}
	rows, err := tx.Query("SELECT rel_path, work_id FROM work_copies WHERE library_id = ?", libraryID)
	if err != nil {
		return snap, "", false, err
	}
	defer rows.Close()
	for rows.Next() {
		var relPath, workID string
		if err := rows.Scan(&relPath, &workID); err != nil {
			return snap, "", false, err
		}
		snap.paths[relPath] = struct{}{}
		snap.works[workID] = struct{}{}
	}
	return snap, at.String, true, rows.Err()
}

// enrollIntakeCopies records as pending the copies this merge created for works
// the library did not hold before (ADR 0021). A fresh path is not enough: a
// rename or move deletes the old copy and creates a new one for the same work,
// and a second copy of a work already present is not new intake either. Every
// copy of a work that is new to the library enrolls, so two of them in one scan
// both do. created_at is the merge's own time, so comparing it with the switch
// time as text (both works.TimestampFormat) excludes older rows kept by a rebind.
func enrollIntakeCopies(tx *sql.Tx, libraryID, enabledAt string, before bindingSnapshot) (int, error) {
	rows, err := tx.Query(
		"SELECT id, rel_path, work_id FROM work_copies WHERE library_id = ? AND created_at > ?",
		libraryID, enabledAt,
	)
	if err != nil {
		return 0, err
	}
	var enroll []string
	for rows.Next() {
		var id, relPath, workID string
		if err := rows.Scan(&id, &relPath, &workID); err != nil {
			rows.Close()
			return 0, err
		}
		_, boundBefore := before.paths[relPath]
		_, workBefore := before.works[workID]
		if !boundBefore && !workBefore {
			enroll = append(enroll, id)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	now := formatWorksTimestamp(time.Now())
	var inserted int
	for _, id := range enroll {
		result, err := tx.Exec(`
			INSERT OR IGNORE INTO intake_ledger (copy_id, library_id, state, updated_at)
			VALUES (?, ?, 'pending', ?)
		`, id, libraryID, now)
		if err != nil {
			return 0, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return 0, err
		}
		inserted += int(n)
	}
	return inserted, nil
}

// IntakeLedger reads the library's counts and the attention rows from offset,
// ordered by directory then copy id.
func (r *Repository) IntakeLedger(libraryID string, limit, offset int) (library.LedgerView, error) {
	counts, err := r.ledgerCounts(libraryID)
	if err != nil {
		return library.LedgerView{}, err
	}
	entries, err := r.attentionEntries(libraryID, limit, offset)
	return library.LedgerView{Counts: counts, Entries: entries}, err
}

func (r *Repository) ledgerCounts(libraryID string) (library.LedgerCounts, error) {
	var counts library.LedgerCounts
	rows, err := r.db.Query("SELECT state, COUNT(*) FROM intake_ledger WHERE library_id = ? GROUP BY state", libraryID)
	if err != nil {
		return counts, err
	}
	defer rows.Close()
	for rows.Next() {
		var state string
		var n int
		if scanErr := rows.Scan(&state, &n); scanErr != nil {
			return counts, scanErr
		}
		if state == string(library.IntakePending) {
			counts.Pending = n
		} else {
			counts.Attention = n
		}
	}
	return counts, rows.Err()
}

func (r *Repository) attentionEntries(libraryID string, limit, offset int) ([]library.LedgerEntry, error) {
	rows, err := r.db.Query(`
		SELECT l.copy_id, wc.work_id, wc.rel_path, COALESCE(l.step, ''), COALESCE(l.reason_code, ''), l.updated_at
		FROM intake_ledger l JOIN work_copies wc ON wc.id = l.copy_id
		WHERE l.library_id = ? AND l.state = 'attention'
		ORDER BY wc.rel_path, l.copy_id
		LIMIT ? OFFSET ?
	`, libraryID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []library.LedgerEntry
	for rows.Next() {
		var e library.LedgerEntry
		var updated string
		if scanErr := rows.Scan(&e.CopyID, &e.WorkCode, &e.RelPath, &e.Step, &e.ReasonCode, &updated); scanErr != nil {
			return nil, scanErr
		}
		if e.UpdatedAt, err = time.Parse(works.TimestampFormat, updated); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// IgnoreIntakeCopy deletes one row; the library id keeps a copy id of another
// library from being ignored through this one.
func (r *Repository) IgnoreIntakeCopy(libraryID, copyID string) error {
	_, err := r.db.Exec("DELETE FROM intake_ledger WHERE library_id = ? AND copy_id = ?", libraryID, copyID)
	return err
}

// IgnoreIntakeState deletes every row of one state.
func (r *Repository) IgnoreIntakeState(libraryID string, state library.IgnoreState) (int, error) {
	res, err := r.db.Exec("DELETE FROM intake_ledger WHERE library_id = ? AND state = ?", libraryID, string(state))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
