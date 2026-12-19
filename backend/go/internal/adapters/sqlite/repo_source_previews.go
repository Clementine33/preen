package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

// Earlier snapshots could have discarded distinct editions of a subtitled work.
type storedPreview struct {
	refresh.Snapshot

	Format int `json:"format"`
}

const previewFormat = 2

// PreviewSnapshot reads the snapshot kept for a number and tag language if it
// was fetched after the given time. After deletion, a snapshot that cannot
// restore the list over retained evidence is a cache miss.
func (r *Repository) PreviewSnapshot(
	ctx context.Context, id works.WorkCode, locale string, after time.Time,
) (refresh.Snapshot, bool, error) {
	var raw string
	var retained bool
	err := r.db.QueryRowContext(ctx, `
		SELECT snapshot_json, EXISTS(SELECT 1 `+retainedEditionSQL+`)
		FROM source_preview_snapshots WHERE rj = ?1 AND locale = ?2 AND fetched_at > ?3
	`, string(id), locale, formatWorksTimestamp(after)).Scan(&raw, &retained)
	if errors.Is(err, sql.ErrNoRows) {
		return refresh.Snapshot{}, false, nil
	}
	if err != nil {
		return refresh.Snapshot{}, false, err
	}
	var data storedPreview
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return refresh.Snapshot{}, false, fmt.Errorf("decode preview snapshot: %w", err)
	}
	if retained {
		in, refusal := works.ValidateImport(id, works.ImportRequest{Editions: data.Editions})
		if refusal != nil {
			return refresh.Snapshot{}, false, nil
		}
		tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return refresh.Snapshot{}, false, err
		}
		defer tx.Rollback()
		next, err := acceptedGroups(tx, in)
		if err != nil || next.Editions == nil {
			return refresh.Snapshot{}, false, err
		}
	}
	return data.Snapshot, data.Format == previewFormat, nil
}

// SavePreviewSnapshot replaces one snapshot under its own fetch time, unless a
// newer one is kept, and deletes every snapshot fetched at or before expired.
// The data must have a core.
func (r *Repository) SavePreviewSnapshot(
	ctx context.Context, id works.WorkCode, locale string, data refresh.Snapshot, expired time.Time,
) error {
	raw, err := json.Marshal(storedPreview{Snapshot: data, Format: previewFormat})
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
// stored evidence. Omitted child declarations keep the catalog's claims.
// Held state is read now; nothing is written.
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
	next, err := acceptedGroups(tx, in)
	if err != nil {
		return works.ResolvedRelation{}, nil, err
	}
	known := evidence.DeclaredChildren[in.Target]
	overlayEvidence(evidence, &next)
	if next.Relations != nil && next.Relations.ChildRJs == nil {
		evidence.DeclaredChildren[in.Target] = known
	}
	detail := works.WorkDetail{
		ID:       in.Target,
		Relation: works.ResolveRoots(evidence, []works.WorkCode{in.Target}).Relations[in.Target],
	}
	if next.Editions != nil {
		detail.Editions = next.Editions.Items
	} else {
		detail.Editions, err = loadEditions(tx, in.Target)
		if err != nil {
			return works.ResolvedRelation{}, nil, err
		}
	}
	if err := fillRelationDetail(tx, &detail, evidence); err != nil {
		return works.ResolvedRelation{}, nil, err
	}
	return detail.Relation, detail.EditionTree, nil
}

func acceptedGroups(tx *sql.Tx, in *works.ValidatedImport) (works.ValidatedImport, error) {
	stored, err := loadSourceStates(tx, in.Target, in.Editions)
	if err != nil {
		return works.ValidatedImport{}, err
	}
	next := *in
	selectEvidence(&next, stored, &works.ImportOutcome{})
	return next, nil
}

// SnapshotEvidence overlays the groups a refresh is about to submit, keeping
// the accepted report or list when that group is absent or stale.
func (r *Repository) SnapshotEvidence(ctx context.Context, in *works.ValidatedImport) (works.Evidence, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return works.Evidence{}, err
	}
	defer tx.Rollback()
	next, err := acceptedGroups(tx, in)
	if err != nil {
		return works.Evidence{}, err
	}
	seeds := []works.WorkCode{in.Target}
	if g := next.Editions; g != nil && g.Evidence.FirstRJ != "" {
		seeds = append(seeds, g.Evidence.FirstRJ)
	}
	if g := next.Relations; g != nil && g.ParentRJ != nil {
		seeds = append(seeds, *g.ParentRJ)
	}
	family, err := loadRelationFamily(tx, seeds)
	if err != nil {
		return works.Evidence{}, err
	}
	overlayEvidence(family.evidence, &next)
	return family.evidence, nil
}

func overlayEvidence(evidence works.Evidence, in *works.ValidatedImport) {
	if in.Editions != nil {
		evidence.Editions[in.Target] = in.Editions.Evidence
	}
	if report := in.Relations; report != nil {
		evidence.Self[in.Target] = works.RelationSelf{
			Source:     report.Source,
			Role:       report.Role,
			Language:   report.Language,
			OriginalRJ: report.OriginalRJ,
			ParentRJ:   report.ParentRJ,
		}
		evidence.DeclaredChildren[in.Target] = report.ChildRJs
	}
}
