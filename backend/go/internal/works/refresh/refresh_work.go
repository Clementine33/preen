package refresh

import (
	"context"
	"slices"

	"github.com/Clementine33/preen/backend/internal/works"
)

func (s *Service) refreshWork(
	ctx context.Context,
	req Request,
	item *WorkResult,
	want map[works.DataGroup]bool,
	storedSource works.Source,
	dynamic works.ImportRequest,
	failure error,
	run *refreshRun,
) error {
	data := works.ImportRequest{}
	rejected := make(rejections)
	if want[works.GroupCore] || want[works.GroupEditions] {
		// Static relations may be imported when the dynamic report has none, so they must be live.
		kept := dynamic.Relations != nil || !want[works.GroupRelations]
		snapshot, err := run.localized(ctx, item.WorkCode, works.SourceDLsite, req.Locale, dynamic.Relations, kept)
		data = snapshot.ImportRequest
		rejected.add(works.SourceDLsite, snapshot.Rejected)
		item.MainURL = snapshot.MainURL
		if err != nil {
			item.Issues = append(
				item.Issues,
				Issue{Source: works.SourceDLsite, Code: "STATIC_FAILED", Message: err.Error()},
			)
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	data.Statistics = dynamic.Statistics
	if dynamic.Relations != nil {
		data.Relations = dynamic.Relations
	}
	if failure != nil {
		item.Issues = append(
			item.Issues,
			Issue{Source: works.SourceDLsite, Code: "DYNAMIC_FAILED", Message: failure.Error()},
		)
	}
	if data.Core != nil && data.Core.CoverURL != nil {
		item.MainURL = *data.Core.CoverURL
	}
	data = s.supplyMissing(ctx, req, item, data, want, run, rejected)
	data = chineseSnapshot(data)
	if want[works.GroupCore] {
		if err := run.originalCircle(ctx, data); err != nil {
			data.Core = nil
			item.Issues = append(
				item.Issues,
				Issue{Group: works.GroupCore, Code: "ORIGINAL_UNAVAILABLE", Message: err.Error()},
			)
		}
	}
	if item.MainURL == "" && !want[works.GroupCore] {
		saved, e := s.catalog.Detail(item.WorkCode)
		if e != nil && e.Kind == works.KindInternal {
			return e
		}
		if e == nil && saved.CoverURL != nil {
			if storedSource == works.SourceDLsite {
				item.MainURL = *saved.CoverURL
			} else if item.BackupURL == "" {
				item.BackupURL = *saved.CoverURL
			}
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	missing := missingGroups(data, want)
	groups := make([]works.DataGroup, 0, len(missing))
	for group := range missing {
		groups = append(groups, group)
	}
	slices.Sort(groups)
	for _, group := range groups {
		item.Issues = append(item.Issues, rejected.unavailable(group))
	}
	data = retain(data, want)
	if len(availableGroups(data)) > 0 {
		outcome, err := s.catalog.Import(item.WorkCode, data)
		item.Outcome = nonNilOutcome(outcome)
		if err != nil {
			item.Issues = append(item.Issues, Issue{Code: err.Code, Message: err.Message})
			if err.Kind == works.KindInternal {
				return err
			}
			return nil
		}
	}
	if e := run.completeAncestors(ctx, req, item); e != nil {
		return e
	}
	return nil
}

func (s *Service) supplyMissing(
	ctx context.Context,
	req Request,
	item *WorkResult,
	data works.ImportRequest,
	want map[works.DataGroup]bool,
	run *refreshRun,
	rejected rejections,
) works.ImportRequest {
	missing := missingGroups(data, want)
	if !missing[works.GroupCore] && !missing[works.GroupRelations] && !missing[works.GroupEditions] {
		return data
	}
	fallback, err := run.localized(ctx, item.WorkCode, works.SourceASMRone, req.Locale, data.Relations, false)
	if err != nil {
		item.Issues = append(
			item.Issues,
			Issue{Source: works.SourceASMRone, Code: "BACKUP_FAILED", Message: err.Error()},
		)
		return data
	}
	item.BackupURL = fallback.MainURL
	rejected.add(works.SourceASMRone, fallback.Rejected)
	if missing[works.GroupCore] {
		data.Core = fallback.Core
	}
	if missing[works.GroupRelations] {
		data.Relations = fallback.Relations
	}
	if missing[works.GroupEditions] {
		data.Editions = fallback.Editions
	}
	return data
}
