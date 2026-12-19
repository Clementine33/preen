package refresh

import (
	"context"
	"maps"
	"slices"
	"sync"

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
	// Static reports used to fill a missing dynamic report must be live.
	kept := dynamic.Relations != nil || !want[works.GroupRelations]
	if want[works.GroupCore] || want[works.GroupEditions] {
		snapshot, err := run.fetch(ctx, item.WorkCode, works.SourceDLsite, req.Locale, kept)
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
	// A missing group and a failed localized title can need the same backup.
	backup := sync.OnceValue(func() Snapshot {
		fallback, err := run.fetch(ctx, item.WorkCode, works.SourceASMRone, req.Locale, false)
		if err != nil {
			item.Issues = append(
				item.Issues,
				Issue{Source: works.SourceASMRone, Code: "BACKUP_FAILED", Message: err.Error()},
			)
			return Snapshot{}
		}
		item.BackupURL = fallback.MainURL
		rejected.add(works.SourceASMRone, fallback.Rejected)
		return fallback
	})
	data = supplyMissing(data, want, backup)
	data, err := supportedSnapshot(ctx, item.WorkCode, retain(data, want), s.states)
	if err != nil {
		return err
	}
	if data.Core != nil {
		if err := run.localizeCore(ctx, item, &data, req.Locale, kept, backup); err != nil {
			return err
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
	for _, group := range slices.Sorted(maps.Keys(missingGroups(data, want))) {
		item.Issues = append(item.Issues, rejected.unavailable(group))
	}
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

func supplyMissing(
	data works.ImportRequest,
	want map[works.DataGroup]bool,
	backup func() Snapshot,
) works.ImportRequest {
	missing := missingGroups(data, want)
	if !missing[works.GroupCore] && !missing[works.GroupRelations] && !missing[works.GroupEditions] {
		return data
	}
	fallback := backup()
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

func (r *refreshRun) localizeCore(
	ctx context.Context,
	item *WorkResult,
	data *works.ImportRequest,
	locale string,
	kept bool,
	backup func() Snapshot,
) error {
	valid, refusal := works.ValidateImport(item.WorkCode, *data)
	if refusal != nil {
		// The import below will return the same refusal for the whole submission.
		return nil
	}
	ev, err := r.service.states.SnapshotEvidence(ctx, valid)
	if err != nil {
		return err
	}
	relation := works.ResolveRoots(ev, []works.WorkCode{item.WorkCode}).Relations[item.WorkCode]

	if err := r.localized(ctx, item.WorkCode, data, locale, relation, kept); err != nil {
		source := works.Source(data.Core.Source)
		data.Core = nil
		item.Issues = append(
			item.Issues,
			Issue{Group: works.GroupCore, Source: source, Code: "STATIC_FAILED", Message: err.Error()},
		)
		if source != works.SourceDLsite {
			return nil
		}
		data.Core = backup().Core
		if data.Core == nil {
			return nil
		}
		if backupErr := r.localized(ctx, item.WorkCode, data, locale, relation, false); backupErr != nil {
			data.Core = nil
			item.Issues = append(
				item.Issues,
				Issue{
					Group:   works.GroupCore,
					Source:  works.SourceASMRone,
					Code:    "BACKUP_FAILED",
					Message: backupErr.Error(),
				},
			)
			return nil
		}
	}
	if err := r.originalCircle(ctx, item.WorkCode, data.Core, relation); err != nil {
		data.Core = nil
		item.Issues = append(
			item.Issues,
			Issue{Group: works.GroupCore, Code: "ORIGINAL_UNAVAILABLE", Message: err.Error()},
		)
	}
	return nil
}
