package sqlite

import (
	"context"
	"database/sql"

	"github.com/Clementine33/preen/backend/internal/works"
)

// addQuery matches the literal text against the number and the title. `%` and
// `_` are ordinary characters here: instr is a substring search, where LIKE
// would read them as wildcards.
//
// A query that is itself a number is a Chain Lookup: that number's own work,
// held or not, or a held work of any original the number connects to. The two
// share one parenthesised OR, so every other filter, library scope included,
// still intersects both.
func (b *listQueryBuilder) addQuery(db *sql.DB, query string) error {
	if code, ok := works.ParseWorkCode(query); ok {
		root, err := externalLookupRoot(db, code)
		if err != nil {
			return err
		}
		b.add("(w.id = ? OR w.id IN ("+chainLookupSQL+"))", code, code, root)
		return nil
	}
	b.add("(instr(w.id, ?) > 0 OR instr(COALESCE(w.title, ''), ?) > 0)", query, query)
	return nil
}

// An external subject has no work_translations row. Resolve its surviving
// report with its family so a rejected static proposal cannot become a root.
func externalLookupRoot(db *sql.DB, code works.WorkCode) (*works.WorkCode, error) {
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var external bool
	if err = tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM relation_reports WHERE subject_rj = ?1)
		AND NOT EXISTS (SELECT 1 FROM works WHERE id = ?1)`, code).Scan(&external); err != nil || !external {
		return nil, err
	}
	ids := []works.WorkCode{code}
	family, err := loadRelationFamily(tx, ids)
	if err != nil {
		return nil, err
	}
	return works.ResolveRoots(family.evidence, ids).Relations[code].OriginalID, nil
}

// editionMembersSQL selects resolved non-original slots. Legacy translations
// retain their relation language. Only a confirmed later page can add Japanese.
const editionMembersSQL = `SELECT tr.work_id, tr.original_work_id, tr.parent_work_id,
    COALESCE(tr.edition_language, tr.language) AS slot, e.first_language AS root_slot
  FROM work_translations tr
  LEFT JOIN edition_evidence e ON e.subject_rj = tr.work_id AND e.first_rj = tr.original_work_id
    AND e.language = COALESCE(tr.edition_language, tr.language)
  WHERE tr.role IN ('parent', 'child')
    AND (COALESCE(tr.edition_language, tr.language) IN ('CHI_HANS', 'CHI_HANT')
      OR (tr.role = 'parent' AND e.language = 'JPN' AND e.first_language IN ('CHI_HANS', 'CHI_HANT')))`

// Match blocksJapaneseFallback for lists imported before edition_evidence.
const legacySlotConflict = `(
    (ed.version_root_rj = ed.work_id AND (ed.language <> 'JPN' OR ed.display_order <> 0))
    OR (ed.version_root_rj <> ed.work_id AND ed.language = 'JPN')
)`

// Group once across all libraries. An unreported root needs an unambiguous
// first slot from its confirmed members. Neither an unresolved list nor a
// rejected proposal naming a different original permits a guessed slot.
const multiEditionSQL = `w.id IN (
  WITH members AS MATERIALIZED (
    SELECT * FROM (` + editionMembersSQL + `) WHERE original_work_id IS NOT NULL
  ),
  slots(work_id, root, slot) AS (
    SELECT work_id, original_work_id, slot FROM members
    UNION ALL
    SELECT m.original_work_id, m.original_work_id,
      COALESCE(r.edition_language, r.language,
        CASE
          WHEN e.unknown_slot = 1 OR e.first_rj <> m.original_work_id THEN NULL
          WHEN e.subject_rj IS NULL AND EXISTS (
            SELECT 1 FROM work_language_editions ed
            WHERE ed.work_id = m.original_work_id AND ` + legacySlotConflict + `
          ) THEN NULL
          WHEN MIN(m.root_slot) = MAX(m.root_slot) THEN MIN(m.root_slot)
          WHEN COUNT(m.root_slot) = 0 AND r.role = 'original' THEN 'JPN'
        END)
    FROM members m
    LEFT JOIN work_translations r ON r.work_id = m.original_work_id
    LEFT JOIN edition_evidence e ON e.subject_rj = m.original_work_id
    WHERE r.role = 'original' OR r.work_id IS NULL
    GROUP BY m.original_work_id
  ),
  held AS MATERIALIZED (
    SELECT slots.* FROM slots JOIN works member ON member.id = slots.work_id
    WHERE member.language IS NOT 'NM' AND slot IN ('JPN', 'CHI_HANS', 'CHI_HANT')
      AND slots.work_id IN (SELECT work_id FROM work_copies)
  )
  SELECT work_id FROM held
  WHERE root IN (SELECT root FROM held GROUP BY root HAVING COUNT(DISTINCT slot) >= 2)
)`

// chainLookupSQL answers the Held members of the originals a work number
// connects to (CONTEXT.md, Chain Lookup). Roots include the number, its resolved
// external original, the chain key of relation rows naming it as work
// or parent, the work whose edition list names it (a work with no resolved
// original there is no root: COALESCE would make it its own), and every
// declarer of it as a child, deliberately not narrowed to its effective parent.
// Expand Chinese members and confirmed Japanese pages of Chinese originals,
// plus Chinese children of the number. Copies in any library count: the library
// scope applies afterwards to what is returned, never to this evidence.
// shortcut: original_work_id and version_root_rj have no index, so a lookup
// scans them; add indexes if large catalogs make it slow.
const chainLookupSQL = `WITH lookup(rj) AS (SELECT ?),
  roots(rj) AS (
    SELECT rj FROM lookup
    UNION SELECT ?
    UNION
    SELECT CASE WHEN cl_rel.role = 'original' THEN cl_rel.work_id ELSE cl_rel.original_work_id END
    FROM work_translations cl_rel
    WHERE cl_rel.work_id IN (SELECT rj FROM lookup) OR cl_rel.parent_work_id IN (SELECT rj FROM lookup)
    UNION
    SELECT CASE WHEN cl_own.work_id IS NULL OR cl_own.role = 'original' THEN cl_ed.work_id
                ELSE cl_own.original_work_id END
    FROM work_language_editions cl_ed
    LEFT JOIN work_translations cl_own ON cl_own.work_id = cl_ed.work_id
    WHERE cl_ed.version_root_rj IN (SELECT rj FROM lookup)
    UNION
    SELECT CASE WHEN cl_dec.role = 'original' THEN cl_dec.work_id ELSE cl_dec.original_work_id END
    FROM work_translations cl_dec
    WHERE cl_dec.work_id IN (SELECT declaring_rj FROM relation_declared_children
                             WHERE child_rj IN (SELECT rj FROM lookup))
       OR cl_dec.parent_work_id IN (SELECT declaring_rj FROM relation_declared_children
                                    WHERE child_rj IN (SELECT rj FROM lookup))
  )
  SELECT cl_root.work_id FROM work_copies cl_root WHERE cl_root.work_id IN (SELECT rj FROM roots)
  UNION
  SELECT cl_tr.work_id FROM (` + editionMembersSQL + `) cl_tr
  WHERE (cl_tr.original_work_id IN (SELECT rj FROM roots) OR cl_tr.parent_work_id IN (SELECT rj FROM lookup))
    AND EXISTS (SELECT 1 FROM work_copies cl_held WHERE cl_held.work_id = cl_tr.work_id)`
