package sqlite

import (
	"database/sql"
	"errors"
	"time"

	"github.com/Clementine33/preen/backend/internal/intake"
	"github.com/Clementine33/preen/backend/internal/works"
)

// IntakeCandidates lists every pending and attention copy with its
// library-relative directory, ordered by directory.
func (r *Repository) IntakeCandidates(libraryID string) ([]intake.Candidate, error) {
	rows, err := r.db.Query(`
		SELECT l.copy_id, wc.rel_path FROM intake_ledger l JOIN work_copies wc ON wc.id = l.copy_id
		WHERE l.library_id = ? ORDER BY wc.rel_path, l.copy_id
	`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []intake.Candidate
	for rows.Next() {
		var c intake.Candidate
		if err := rows.Scan(&c.CopyID, &c.RelPath); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SettleIntake deletes the finished rows and updates the others in one
// transaction. A row the user ignored meanwhile is gone, so its update matches
// nothing and is not recreated.
func (r *Repository) SettleIntake(libraryID string, settlements []intake.Settlement) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := formatWorksTimestamp(time.Now())
	for _, s := range settlements {
		if s.Done {
			_, err = tx.Exec("DELETE FROM intake_ledger WHERE library_id = ? AND copy_id = ?", libraryID, s.CopyID)
		} else {
			_, err = tx.Exec(`
				UPDATE intake_ledger SET state = ?, step = ?, reason_code = ?, updated_at = ?
				WHERE library_id = ? AND copy_id = ?
			`, s.State, s.Step, s.ReasonCode, now, libraryID, s.CopyID)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SaveIntakeRun skips the write if the library was deleted mid-run.
func (r *Repository) SaveIntakeRun(run intake.Run) (bool, error) {
	var finished any
	if run.FinishedAt != nil {
		finished = formatWorksTimestamp(*run.FinishedAt)
	}
	res, err := r.db.Exec(`
		INSERT OR REPLACE INTO intake_run
		(library_id, result, reason_code, workset_id, step, phase, done, total, passed, attention, deferred, started_at, finished_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM libraries WHERE id = ?)
	`, run.LibraryID, string(run.Result), run.ReasonCode, run.WorksetID, run.Step, run.Phase, run.Done, run.Total,
		run.Passed, run.Attention, run.Deferred, formatWorksTimestamp(run.StartedAt), finished, run.LibraryID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// GetIntakeRun returns the library's summary, nil when it has none.
func (r *Repository) GetIntakeRun(libraryID string) (*intake.Run, error) {
	var run intake.Run
	var result, started string
	var finished sql.NullString
	err := r.db.QueryRow(`
		SELECT library_id, result, reason_code, workset_id, step, phase, done, total, passed, attention, deferred, started_at, finished_at
		FROM intake_run WHERE library_id = ?
	`, libraryID).Scan(&run.LibraryID, &result, &run.ReasonCode, &run.WorksetID, &run.Step, &run.Phase,
		&run.Done, &run.Total, &run.Passed, &run.Attention, &run.Deferred, &started, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	run.Result = intake.Result(result)
	if run.StartedAt, err = time.Parse(works.TimestampFormat, started); err != nil {
		return nil, err
	}
	if finished.Valid {
		t, err := time.Parse(works.TimestampFormat, finished.String)
		if err != nil {
			return nil, err
		}
		run.FinishedAt = &t
	}
	return &run, nil
}

// InterruptIntakeRuns marks every summary a dead process left running and sets
// those libraries' attention rows back to pending with step and reason cleared:
// settlement is one transaction at the end of a run, so an interrupted run
// judged nothing and an old attention reason would be stale.
func (r *Repository) InterruptIntakeRuns(finishedAt time.Time) (int, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`
		UPDATE intake_ledger SET state = 'pending', step = '', reason_code = '', updated_at = ?
		WHERE state = 'attention' AND library_id IN (SELECT library_id FROM intake_run WHERE result = 'running')
	`, formatWorksTimestamp(finishedAt)); err != nil {
		return 0, err
	}
	res, err := tx.Exec(`
		UPDATE intake_run SET result = 'interrupted', phase = '', finished_at = ? WHERE result = 'running'
	`, formatWorksTimestamp(finishedAt))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(n), tx.Commit()
}
