package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/Clementine33/preen/backend/internal/works"
)

// ImportMetadata applies one validated submission inside a single transaction:
// the groups that supersede what is stored are written, referenced numbers stay
// external, and affected derived relations are recomputed. Any refusal rolls back, so
// a submission never leaves some groups written and others not.
func (r *Repository) ImportMetadata(in *works.ValidatedImport, now time.Time) (works.ImportOutcome, error) {
	outcome, err := r.importMetadataLocked(in, now)
	if err != nil {
		return works.ImportOutcome{}, err
	}
	r.catalogChanged()
	return outcome, nil
}

// importMetadataLocked holds importMu for the whole transaction; the deferred
// unlock is registered first, so rollback runs before it on every exit.
func (r *Repository) importMetadataLocked(in *works.ValidatedImport, now time.Time) (works.ImportOutcome, error) {
	queued := time.Now()
	r.importMu.Lock()
	defer r.importMu.Unlock()
	locked := time.Now()
	tx, err := r.db.Begin()
	if err != nil {
		return works.ImportOutcome{}, err
	}
	defer tx.Rollback()
	if r.importBeginWait != nil {
		r.importBeginWait(locked.Sub(queued), time.Since(locked))
	}

	// A submission describes a work the catalog already knows. A work becomes
	// known by being found on disk; an import is not a second way to create one,
	// which is what keeps the directory name the single authority on identity.
	if exists, existsErr := workExists(tx, in.Target); existsErr != nil {
		return works.ImportOutcome{}, existsErr
	} else if !exists {
		return works.ImportOutcome{}, works.NotFound(works.CodeWorkNotFound, "no such work")
	}

	outcome := works.ImportOutcome{}
	storedStates, err := loadSourceStates(tx, in.Target, in.Editions)
	if err != nil {
		return works.ImportOutcome{}, err
	}

	// Apply groups in a fixed order within the same transaction.
	if in.Core != nil {
		if err := applyCoreGroup(tx, in.Target, in.Core, storedStates, &outcome, now); err != nil {
			return works.ImportOutcome{}, err
		}
	}
	if in.Statistics != nil {
		if err := applyStatisticsGroup(tx, in.Target, in.Statistics, storedStates, &outcome); err != nil {
			return works.ImportOutcome{}, err
		}
	}
	if err := applyEvidence(tx, in, storedStates, &outcome); err != nil {
		return works.ImportOutcome{}, err
	}

	if err := tx.Commit(); err != nil {
		return works.ImportOutcome{}, err
	}
	return outcome, nil
}

const retainedEditionSQL = `FROM edition_evidence WHERE subject_rj = ?1 AND NOT EXISTS (
	SELECT 1 FROM work_source_state WHERE work_id = ?1 AND data_group = 'editions'
)`

// A retained projection limits incoming lists but never counts as a complete
// group when planning a refresh after a rescan.
func loadSourceStates(
	tx *sql.Tx,
	id works.WorkCode,
	incoming *works.EditionsGroup,
) (map[works.DataGroup]works.SourceState, error) {
	rows, err := tx.Query(
		`SELECT data_group, source, fetched_at, FALSE FROM work_source_state WHERE work_id = ?1
		UNION ALL SELECT 'relations', source, fetched_at, FALSE FROM relation_reports WHERE subject_rj = ?1
		UNION ALL SELECT 'editions', source, fetched_at, TRUE `+retainedEditionSQL+` AND ?2`, id, incoming != nil,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := make(map[works.DataGroup]works.SourceState)
	for rows.Next() {
		var (
			group    string
			source   string
			fetched  string
			retained bool
		)
		if err := rows.Scan(&group, &source, &fetched, &retained); err != nil {
			return nil, err
		}
		at, err := time.Parse(works.TimestampFormat, fetched)
		if err != nil {
			return nil, err
		}
		// The same fetch may restore its deleted list, never change retained facts.
		if retained && incoming != nil && at.Equal(incoming.FetchedAt) {
			evidence := newEvidence()
			const query = selectEditionEvidence + " WHERE subject_rj = ?"
			err = scanRows(context.Background(), tx, query, func(rows *sql.Rows) error {
				return scanEditionEvidence(rows, evidence, func(string) {})
			}, id)
			if err != nil {
				return nil, err
			}
			if evidence.Editions[id] == incoming.Evidence {
				continue
			}
		}
		states[works.DataGroup(group)] = works.SourceState{Source: works.Source(source), FetchedAt: at.UnixNano()}
	}
	return states, rows.Err()
}

// recordGroup marks a group as applied, or as ignored with its reason.
func recordGroup(
	outcome *works.ImportOutcome,
	group works.DataGroup,
	decision works.GroupDecision,
	applied works.AppliedGroup,
) bool {
	if !decision.Apply {
		outcome.Ignored = append(outcome.Ignored, works.IgnoredGroup{
			DataGroup: group,
			Reason:    decision.Reason,
			Message:   decision.Message,
		})
		return false
	}
	outcome.Applied = append(outcome.Applied, applied)
	return true
}

// touchSourceState records the fetch that a group's data now comes from.
func touchSourceState(tx *sql.Tx, id works.WorkCode, group works.DataGroup, source works.Source, at time.Time) error {
	_, err := tx.Exec(`
		INSERT INTO work_source_state (work_id, data_group, source, fetched_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(work_id, data_group) DO UPDATE SET source = excluded.source, fetched_at = excluded.fetched_at
	`, string(id), string(group), string(source), formatWorksTimestamp(at))
	return err
}

// applyCoreGroup replaces the work's basic description. The group is a complete
// snapshot, so a field the submission left out is cleared rather than kept: an
// absent title means "the source reports no title", not "keep the old one".
func applyCoreGroup(
	tx *sql.Tx,
	target works.WorkCode,
	group *works.CoreGroup,
	stored map[works.DataGroup]works.SourceState,
	outcome *works.ImportOutcome,
	now time.Time,
) error {
	state, present := stored[works.GroupCore]
	decision := works.DecideGroup(works.GroupCore, group.Source, group.FetchedAt.UnixNano(), state, present)
	if !recordGroup(outcome, works.GroupCore, decision, works.AppliedGroup{DataGroup: works.GroupCore}) {
		return nil
	}

	var circleID *string
	if group.Circle != nil {
		// A circle without a source-assigned number can only be recognized
		// within this work, so that is the scope its identity has.
		workScope := &target
		if group.Circle.SourceID != nil {
			workScope = nil
		}
		id, err := upsertEntity(
			tx,
			"circles",
			"source_circle_id",
			group.Source,
			group.Circle.SourceID,
			group.Circle.Name,
			workScope,
		)
		if err != nil {
			return err
		}
		circleID = &id
	}

	if _, err := tx.Exec(`
		UPDATE works
		SET title = ?, title_language = ?, language = ?, circle_id = ?, nsfw = ?, age_category = ?, release_date = ?, source_url = ?,
		    cover_url = ?, sample_cover_url = ?, series_id = ?, series_name = ?,
		    updated_at = ?
		WHERE id = ?
	`, nullableString(group.Title), nullableString(group.TitleLanguage), nullableString(group.Language), circleID,
		nullableBool(group.NSFW), nullableInt(group.AgeCategory), nullableString(group.ReleaseDate),
		nullableString(group.SourceURL), nullableString(group.CoverURL),
		nullableString(group.SampleCoverURL), nullableString(group.SeriesID), nullableString(group.SeriesName),
		formatWorksTimestamp(now), string(target),
	); err != nil {
		return err
	}

	if err := replaceWorkEntities(
		tx,
		target,
		"work_voice_actors",
		"voice_actors",
		"source_voice_actor_id",
		group.Source,
		group.VoiceActors,
	); err != nil {
		return err
	}
	if err := replaceWorkEntities(
		tx,
		target,
		"work_tags",
		"tags",
		"source_tag_id",
		group.Source,
		group.Tags,
	); err != nil {
		return err
	}
	// Entities that exist only within this work and that nothing points at any
	// more would otherwise accumulate silently as the work is re-imported.
	if err := deleteScopedEntities(tx, target, "circles", "source_circle_id"); err != nil {
		return err
	}
	return touchSourceState(tx, target, works.GroupCore, group.Source, group.FetchedAt)
}

// replaceWorkEntities rewrites one many-to-many side of a work: the named
// entities are created or reused, then the work's join rows are replaced so the
// list is exactly what the submission named, in the order it named them.
func replaceWorkEntities(
	tx *sql.Tx,
	target works.WorkCode,
	joinTable, entityTable, entitySourceIDColumn string,
	source works.Source,
	entities []works.EntityInput,
) error {
	if _, err := tx.Exec("DELETE FROM "+joinTable+" WHERE work_id = ?", string(target)); err != nil {
		return err
	}
	// An upstream payload can name the same entity twice - the same credited
	// actor listed under two spellings of one number, say. The join table holds
	// one row per entity, so the second mention keeps the first one's position
	// rather than colliding with it.
	seen := map[string]struct{}{}
	position := 0
	for _, entity := range entities {
		workScope := &target
		if entity.SourceID != nil {
			workScope = nil
		}
		id, err := upsertEntity(tx, entityTable, entitySourceIDColumn, source, entity.SourceID, entity.Name, workScope)
		if err != nil {
			return err
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		if _, err := tx.Exec(
			"INSERT INTO "+joinTable+" (work_id, "+entityIDColumn(entityTable)+", position) VALUES (?, ?, ?)",
			string(target), id, position,
		); err != nil {
			return err
		}
		position++
	}
	return deleteScopedEntities(tx, target, entityTable, entitySourceIDColumn)
}

// entityIDColumn names the entity foreign key of a join table.
func entityIDColumn(entityTable string) string {
	switch entityTable {
	case "voice_actors":
		return "voice_actor_id"
	default:
		return "tag_id"
	}
}

// upsertEntity finds or creates one source entity. Two identities are possible:
// the source's own number when it has one, and otherwise the (source, work,
// name) triple, which keeps the row's id stable across refreshes instead of
// minting a new one every time.
func upsertEntity(
	tx *sql.Tx,
	table, sourceIDColumn string,
	source works.Source,
	sourceID *string,
	name string,
	workScope *works.WorkCode,
) (string, error) {
	var (
		found string
		err   error
	)
	if sourceID != nil {
		err = tx.QueryRow(
			"SELECT id FROM "+table+" WHERE source = ? AND "+sourceIDColumn+" = ?",
			string(source), *sourceID,
		).Scan(&found)
	} else {
		var workID any
		if workScope != nil {
			workID = string(*workScope)
		}
		err = tx.QueryRow(
			"SELECT id FROM "+table+" WHERE source = ? AND "+sourceIDColumn+" IS NULL AND work_id IS ? AND name = ?",
			string(source), workID, name,
		).Scan(&found)
	}
	if err == nil {
		if sourceID != nil && (table == "tags" || table == "circles") {
			// Accepted snapshots refresh display names without changing entity identity.
			if _, updateErr := tx.Exec("UPDATE "+table+" SET name = ? WHERE id = ?", name, found); updateErr != nil {
				return "", updateErr
			}
		}
		return found, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}

	id := uuid.NewString()
	var workID any
	if workScope != nil {
		workID = string(*workScope)
	}
	if _, err := tx.Exec(
		"INSERT INTO "+table+" (id, source, "+sourceIDColumn+", name, work_id) VALUES (?, ?, ?, ?, ?)",
		id, string(source), nullableString(sourceID), name, workID,
	); err != nil {
		return "", err
	}
	return id, nil
}

// deleteScopedEntities removes the entities that exist only within this work
// and that no row points at any more.
func deleteScopedEntities(tx *sql.Tx, target works.WorkCode, table, sourceIDColumn string) error {
	var reference string
	switch table {
	case "circles":
		reference = "SELECT 1 FROM works w WHERE w.circle_id = " + table + ".id"
	case "voice_actors":
		reference = "SELECT 1 FROM work_voice_actors j WHERE j.voice_actor_id = " + table + ".id"
	default:
		reference = "SELECT 1 FROM work_tags j WHERE j.tag_id = " + table + ".id"
	}
	_, err := tx.Exec(
		"DELETE FROM "+table+" WHERE work_id = ? AND "+sourceIDColumn+" IS NULL AND NOT EXISTS ("+reference+")",
		string(target),
	)
	return err
}

// applyStatisticsGroup writes the sales figure. Sales have one source and one
// only, so the only question is whether this fetch is newer than the stored one.
func applyStatisticsGroup(
	tx *sql.Tx,
	target works.WorkCode,
	group *works.StatisticsGroup,
	stored map[works.DataGroup]works.SourceState,
	outcome *works.ImportOutcome,
) error {
	state, present := stored[works.GroupStatistics]
	decision := works.DecideGroup(
		works.GroupStatistics, works.StatisticsSource, group.FetchedAt.UnixNano(), state, present,
	)
	if !recordGroup(outcome, works.GroupStatistics, decision, works.AppliedGroup{
		DataGroup: works.GroupStatistics,
		DLCount:   group.DLCount,
	}) {
		return nil
	}
	if _, err := tx.Exec(`
		INSERT INTO work_statistics (work_id, dl_count) VALUES (?, ?)
		ON CONFLICT(work_id) DO UPDATE SET dl_count = excluded.dl_count
	`, string(target), nullableInt(group.DLCount)); err != nil {
		return err
	}
	return touchSourceState(tx, target, works.GroupStatistics, works.StatisticsSource, group.FetchedAt)
}

// applyEditionsGroup replaces the work's declared language editions, keeping
// what is known about a page's listing while the list still names it.
func applyEditionsGroup(tx *sql.Tx, target works.WorkCode, group *works.EditionsGroup) error {
	previous, err := loadEditions(tx, target)
	if err != nil {
		return err
	}
	listed := map[works.WorkCode]*bool{}
	for _, edition := range previous {
		listed[edition.VersionRootRJ] = edition.Listed
	}
	if _, err := tx.Exec("DELETE FROM work_language_editions WHERE work_id = ?", string(target)); err != nil {
		return err
	}
	for _, edition := range group.Items {
		if _, err := tx.Exec(`
			INSERT INTO work_language_editions
			    (work_id, version_root_rj, language, label, source_edition_id, display_order, listed)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, string(target), string(edition.VersionRootRJ), edition.Language,
			nullableString(edition.Label), nullableString(edition.EditionID), edition.DisplayOrder,
			nullableBool(listed[edition.VersionRootRJ]),
		); err != nil {
			return err
		}
	}
	fact := group.Evidence
	if _, err := tx.Exec(`
        INSERT OR REPLACE INTO edition_evidence
            (subject_rj, language, first_rj, first_language, problem, unknown_slot, source, fetched_at)
        VALUES (?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)
    `, target, fact.Language, fact.FirstRJ, fact.FirstLanguage, fact.Problem, fact.UnknownSlot,
		group.Source, formatWorksTimestamp(group.FetchedAt)); err != nil {
		return err
	}
	return touchSourceState(tx, target, works.GroupEditions, group.Source, group.FetchedAt)
}

// workExists reports whether a work row is present.
func workExists(tx *sql.Tx, id works.WorkCode) (bool, error) {
	var count int
	if err := tx.QueryRow("SELECT COUNT(*) FROM works WHERE id = ?", string(id)).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

// ==================== nullable helpers ====================

func nullableString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableInt(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableBool(value *bool) any {
	if value == nil {
		return nil
	}
	return boolToInt(*value)
}

func nullableCode(value *works.WorkCode) any {
	if value == nil {
		return nil
	}
	return string(*value)
}
