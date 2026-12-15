package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

// PreviewSnapshot reads the snapshot kept for a number and tag language if it
// was fetched after the given time.
func (r *Repository) PreviewSnapshot(
	ctx context.Context, id works.WorkCode, locale string, after time.Time,
) (refresh.Snapshot, bool, error) {
	var raw string
	err := r.db.QueryRowContext(ctx, `
		SELECT snapshot_json FROM source_preview_snapshots WHERE rj = ? AND locale = ? AND fetched_at > ?
	`, string(id), locale, formatWorksTimestamp(after)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return refresh.Snapshot{}, false, nil
	}
	if err != nil {
		return refresh.Snapshot{}, false, err
	}
	var data refresh.Snapshot
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return refresh.Snapshot{}, false, fmt.Errorf("decode preview snapshot: %w", err)
	}
	return data, true, nil
}

// SavePreviewSnapshot replaces one snapshot under its own fetch time, unless a
// newer one is kept, and deletes every snapshot fetched at or before expired.
// The data must have a core.
func (r *Repository) SavePreviewSnapshot(
	ctx context.Context, id works.WorkCode, locale string, data refresh.Snapshot, expired time.Time,
) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO source_preview_snapshots (rj, locale, snapshot_json, fetched_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(rj, locale) DO UPDATE SET
			snapshot_json = excluded.snapshot_json,
			fetched_at = excluded.fetched_at
		WHERE excluded.fetched_at >= source_preview_snapshots.fetched_at
	`, string(id), locale, string(raw), data.Core.FetchedAt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(
		ctx, `DELETE FROM source_preview_snapshots WHERE fetched_at <= ?`, formatWorksTimestamp(expired),
	); err != nil {
		return err
	}
	return tx.Commit()
}

// PreviewRelations resolves a submission's relations and edition tree over the
// stored evidence, as if it were imported. Children the catalog already knows
// stay; held state is read now; nothing is written.
func (r *Repository) PreviewRelations(
	ctx context.Context, in *works.ValidatedImport,
) (works.ResolvedRelation, []works.EditionSlot, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return works.ResolvedRelation{}, nil, err
	}
	defer tx.Rollback()
	evidence, err := loadEvidenceContext(ctx, tx)
	if err != nil {
		return works.ResolvedRelation{}, nil, err
	}
	if report := in.Relations; report != nil {
		evidence.Self[in.Target] = works.RelationSelf{
			Role: report.Role, Language: report.Language, OriginalRJ: report.OriginalRJ, ParentRJ: report.ParentRJ,
		}
		children := slices.Concat(evidence.DeclaredChildren[in.Target], report.ChildRJs)
		slices.Sort(children)
		evidence.DeclaredChildren[in.Target] = slices.Compact(children)
	}
	detail := works.WorkDetail{
		ID:       in.Target,
		Relation: works.ResolveRoots(evidence, []works.WorkCode{in.Target}).Relations[in.Target],
	}
	if in.Editions != nil {
		detail.Editions = in.Editions.Items
	}
	if err := fillRelationDetail(tx, &detail, evidence); err != nil {
		return works.ResolvedRelation{}, nil, err
	}
	return detail.Relation, detail.EditionTree, nil
}
