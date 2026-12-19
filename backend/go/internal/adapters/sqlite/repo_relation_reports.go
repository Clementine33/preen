package sqlite

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"time"

	"github.com/Clementine33/preen/backend/internal/works"
)

// ImportRelationReport atomically accepts external evidence, validates the
// resulting graph and updates dependent catalog works, without creating works.
func (r *Repository) ImportRelationReport(
	target works.WorkCode,
	group *works.RelationsGroup,
) (works.ImportOutcome, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return works.ImportOutcome{}, err
	}
	defer tx.Rollback()
	states, err := loadSourceStates(tx, target, nil)
	if err != nil {
		return works.ImportOutcome{}, err
	}
	outcome := works.ImportOutcome{}
	in := &works.ValidatedImport{Target: target, Relations: group}
	if err := applyEvidence(tx, in, states, &outcome); err != nil {
		return works.ImportOutcome{}, err
	}
	if err := tx.Commit(); err != nil {
		return works.ImportOutcome{}, err
	}
	r.catalogChanged()
	return outcome, nil
}

func selectEvidence(
	in *works.ValidatedImport,
	stored map[works.DataGroup]works.SourceState,
	outcome *works.ImportOutcome,
) {
	accept := func(group works.DataGroup, source works.Source, fetched time.Time) bool {
		state, present := stored[group]
		decision := works.DecideGroup(group, source, fetched.UnixNano(), state, present)
		return recordGroup(outcome, group, decision, works.AppliedGroup{DataGroup: group})
	}
	editions, report := in.Editions, in.Relations
	if editions != nil && !accept(works.GroupEditions, editions.Source, editions.FetchedAt) {
		in.Editions = nil
	}
	if report != nil && !accept(works.GroupRelations, report.Source, report.FetchedAt) {
		in.Relations = nil
	}
}

// Decide both groups independently before replacing either. A static-only
// submission can change the effective relation of an entire family.
func applyEvidence(
	tx *sql.Tx,
	in *works.ValidatedImport,
	stored map[works.DataGroup]works.SourceState,
	outcome *works.ImportOutcome,
) error {
	next := *in
	selectEvidence(&next, stored, outcome)
	editions, report := next.Editions, next.Relations
	if editions == nil && report == nil {
		return nil
	}

	target := in.Target
	before, err := loadRelationFamily(tx, []works.WorkCode{target})
	if err != nil {
		return err
	}
	if editions != nil {
		if err = applyEditionsGroup(tx, target, editions); err != nil {
			return err
		}
	}
	if report != nil {
		if err = replaceReport(tx, target, report); err != nil {
			return err
		}
	}
	// Seed with the old family so even disconnected members lose stale links.
	after, err := loadRelationFamily(tx, slices.Collect(maps.Keys(before.members)))
	if err != nil {
		return err
	}
	resolution := works.Resolve(after.evidence)
	if violation := works.ValidateResolvedRelations(after.evidence, resolution); violation != nil {
		return works.Invalid(violation.Code, violation.Message)
	}
	if err := recomputeRelations(tx, resolution, slices.Sorted(maps.Keys(after.members))); err != nil {
		return err
	}
	affected := works.AffectedWorks(before.evidence, after.evidence, []works.WorkCode{target})
	outcome.Warnings = warningsFor(resolution.Warnings, affected)
	return nil
}

func replaceReport(tx *sql.Tx, target works.WorkCode, group *works.RelationsGroup) error {
	if _, execErr := tx.Exec("DELETE FROM relation_reports WHERE subject_rj = ?", string(target)); execErr != nil {
		return execErr
	}

	if _, execErr := tx.Exec(`
		INSERT INTO relation_reports (subject_rj, role, language, original_rj, parent_rj, source, fetched_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, string(target), string(group.Role), nullableString(group.Language),
		nullableCode(group.OriginalRJ), nullableCode(group.ParentRJ),
		string(group.Source), formatWorksTimestamp(group.FetchedAt),
	); execErr != nil {
		return execErr
	}
	for _, child := range group.ChildRJs {
		if _, execErr := tx.Exec(`
			INSERT INTO relation_declared_children (declaring_rj, child_rj)
			VALUES (?, ?)
		`, string(target), string(child)); execErr != nil {
			return execErr
		}
	}

	return nil
}

// warningsFor keeps the warnings about the works a change reached.
func warningsFor(warnings []works.RelationWarning, affected []works.WorkCode) []works.RelationWarning {
	inScope := make(map[works.WorkCode]struct{}, len(affected))
	for _, id := range affected {
		inScope[id] = struct{}{}
	}
	var kept []works.RelationWarning
	for _, warning := range warnings {
		if _, ok := inScope[warning.WorkID]; ok {
			kept = append(kept, warning)
		}
	}
	return kept
}

// loadEvidence reads all accepted reports, declarations and edition evidence.
func loadEvidence(tx *sql.Tx) (works.Evidence, error) {
	return loadEvidenceContext(context.Background(), tx)
}

func loadEvidenceContext(ctx context.Context, tx *sql.Tx) (works.Evidence, error) {
	evidence := newEvidence()
	for _, query := range []struct {
		sql  string
		scan func(*sql.Rows) error
	}{
		{selectReport, func(rows *sql.Rows) error { return scanReport(rows, evidence, func(string) {}) }},
		{selectEditionEvidence, func(rows *sql.Rows) error { return scanEditionEvidence(rows, evidence, func(string) {}) }},
	} {
		if err := scanRows(ctx, tx, query.sql, query.scan); err != nil {
			return evidence, err
		}
	}
	childRows, err := tx.QueryContext(ctx, "SELECT declaring_rj, child_rj FROM relation_declared_children")
	if err != nil {
		return evidence, err
	}
	defer childRows.Close()
	for childRows.Next() {
		if err := ctx.Err(); err != nil {
			return evidence, err
		}
		var declaring, child string
		if err := childRows.Scan(&declaring, &child); err != nil {
			return evidence, err
		}
		evidence.DeclaredChildren[works.WorkCode(declaring)] = append(
			evidence.DeclaredChildren[works.WorkCode(declaring)], works.WorkCode(child),
		)
	}
	return evidence, childRows.Err()
}

// recomputeRelations rewrites the derived relation of every affected work from
// the evidence, deleting a row whose resolution says nothing at all - a work
// that gave up its parent has no derived values left to keep.
func recomputeRelations(tx *sql.Tx, resolution works.Resolution, affected []works.WorkCode) error {
	for _, id := range affected {
		relation := resolution.Relations[id]
		if relation.IsEmpty() {
			if _, err := tx.Exec("DELETE FROM work_translations WHERE work_id = ?", string(id)); err != nil {
				return err
			}
			continue
		}
		var role any
		if relation.Role != nil {
			role = string(*relation.Role)
		}
		if _, err := tx.Exec(
			`
			INSERT INTO work_translations (work_id, role, language, original_work_id, parent_work_id, edition_language)
			SELECT ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM works WHERE id = ?)
			ON CONFLICT(work_id) DO UPDATE SET
				role = excluded.role,
				language = excluded.language,
				original_work_id = excluded.original_work_id,
				parent_work_id = excluded.parent_work_id,
				edition_language = excluded.edition_language
			WHERE (role, language, original_work_id, parent_work_id, edition_language)
				IS NOT (excluded.role, excluded.language, excluded.original_work_id,
				        excluded.parent_work_id, excluded.edition_language)
		`,
			string(id),
			role,
			nullableString(relation.Language),
			nullableCode(relation.OriginalID),
			nullableCode(relation.ParentID),
			nullableString(relation.EditionLanguage),
			string(id),
		); err != nil {
			return err
		}
	}
	return nil
}

// RelationParent resolves the effective parent of a canonical number, including external reports.
func (r *Repository) RelationParent(ctx context.Context, id works.WorkCode) (*works.WorkCode, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	evidence, err := loadEvidence(tx)
	if err != nil {
		return nil, err
	}
	return works.Resolve(evidence).Relations[id].ParentID, nil
}
