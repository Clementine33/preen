package sqlite

import (
	"context"
	"encoding/json"

	"github.com/Clementine33/preen/backend/internal/works"
)

// ChineseEditionPages lists the distinct Chinese edition page numbers the given
// works declare, in number order.
func (r *Repository) ChineseEditionPages(ctx context.Context, ids []works.WorkCode) ([]works.WorkCode, error) {
	raw, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT e.version_root_rj FROM work_language_editions e
		LEFT JOIN work_translations t ON t.work_id = e.work_id
		WHERE e.language IN ('CHI_HANS','CHI_HANT') AND e.work_id IN (SELECT value FROM json_each(?))
		  AND e.version_root_rj IS NOT CASE WHEN t.role = 'original' THEN t.work_id ELSE t.original_work_id END
		ORDER BY version_root_rj
	`, string(raw))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pages []works.WorkCode
	for rows.Next() {
		var page works.WorkCode
		if err := rows.Scan(&page); err != nil {
			return nil, err
		}
		pages = append(pages, page)
	}
	return pages, rows.Err()
}

// SetEditionPagesListed stores one existence check on every row naming a
// checked number: those also in listed have a page, the others have none.
func (r *Repository) SetEditionPagesListed(ctx context.Context, checked, listed []works.WorkCode) error {
	checkedJSON, err := json.Marshal(checked)
	if err != nil {
		return err
	}
	listedJSON, err := json.Marshal(listed)
	if err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, `
		UPDATE work_language_editions
		SET listed = EXISTS (SELECT 1 FROM json_each(?) WHERE value = version_root_rj)
		WHERE version_root_rj IN (SELECT value FROM json_each(?))
	`, string(listedJSON), string(checkedJSON)); err != nil {
		return err
	}
	r.catalogChanged()
	return nil
}
