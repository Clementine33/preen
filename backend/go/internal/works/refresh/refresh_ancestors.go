package refresh

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Clementine33/preen/backend/internal/works"
)

// parentReport is one parent's share of a batched dynamic answer. Without data
// or err, DLsite has no page for the number.
type parentReport struct {
	data works.ImportRequest
	err  error
}

// parentReports fetches in batches the parents that the selected works' dynamic
// reports name, so that following the chains need not ask for them one by one.
// Reports the import will not apply are skipped: their parent is not followed.
func (s *Service) parentReports(
	ctx context.Context,
	req Request,
	dynamic map[works.WorkCode]works.ImportRequest,
	states map[works.WorkCode]map[works.DataGroup]works.SourceState,
) (map[works.WorkCode]parentReport, error) {
	ids := []works.WorkCode{}
	for child, data := range dynamic {
		report := chineseSnapshot(data).Relations
		if report == nil || report.ParentRJ == nil {
			continue
		}
		id, ok := works.ParseWorkCode(*report.ParentRJ)
		if !ok || dynamic[id].Relations != nil {
			continue
		}
		at, err := time.Parse(works.TimestampFormat, report.FetchedAt)
		if err != nil {
			continue
		}
		stored, present := states[child][works.GroupRelations]
		source := works.Source(report.Source)
		if works.DecideGroup(works.GroupRelations, source, at.UnixNano(), stored, present).Apply {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || ctx.Err() != nil {
		return nil, nil
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	parentStates, err := s.states.MetadataStates(ctx, ids)
	if err != nil {
		return nil, err
	}
	ids = slices.DeleteFunc(ids, func(id works.WorkCode) bool {
		return !wanted(req.Mode, parentStates[id])[works.GroupRelations]
	})
	out := make(map[works.WorkCode]parentReport, len(ids))
	for batch := range slices.Chunk(ids, dynamicBatch) {
		if ctx.Err() != nil {
			break
		}
		found, err := s.dlsite.FetchDynamic(ctx, batch, req.Locale)
		for _, id := range batch {
			out[id] = parentReport{data: found[id], err: err}
		}
	}
	return out, nil
}

func (r *refreshRun) completeAncestors(ctx context.Context, req Request, item *WorkResult) error {
	// shortcut: serialize ancestor imports within one refresh, parallelize if parent chains become slow.
	r.upstream.Lock()
	defer r.upstream.Unlock()
	path := map[works.WorkCode]bool{item.WorkCode: true}
	issues, err := r.follow(ctx, req, item.WorkCode, path)
	item.Issues = append(item.Issues, issues...)
	return err
}

func (r *refreshRun) follow(
	ctx context.Context,
	req Request,
	subject works.WorkCode,
	path map[works.WorkCode]bool,
) ([]Issue, error) {
	if ctx.Err() != nil {
		return nil, nil
	}
	parent, err := r.service.states.RelationParent(ctx, subject)
	if err != nil || parent == nil {
		return nil, err
	}
	id := *parent
	if path[id] {
		return []Issue{{Code: works.CodeRelationCycle, Message: "upstream cycle at " + string(id)}}, nil
	}
	if previous, done := r.finished[id]; done {
		return previous, nil
	}
	path[id] = true
	issues, err := r.refreshAncestor(ctx, req, id)
	if err == nil {
		more, followErr := r.follow(ctx, req, id, path)
		issues = append(issues, more...)
		err = followErr
	}
	delete(path, id)
	if err == nil {
		r.finished[id] = issues
	}
	return issues, err
}

// refreshAncestor imports only relation evidence; source pages never become catalog works.
func (r *refreshRun) refreshAncestor(ctx context.Context, req Request, id works.WorkCode) ([]Issue, error) {
	states, err := r.service.states.MetadataStates(ctx, []works.WorkCode{id})
	if err != nil {
		return nil, err
	}
	if !wanted(req.Mode, states[id])[works.GroupRelations] {
		return nil, nil
	}
	issues := []Issue{}
	rejected := make(rejections)
	data := r.dynamic[id]
	if data.Relations == nil {
		parent, fetched := r.parents[id]
		if !fetched {
			found, fetchErr := r.service.dlsite.FetchDynamic(ctx, []works.WorkCode{id}, req.Locale)
			parent = parentReport{data: found[id], err: fetchErr}
		}
		if parent.err != nil {
			issues = append(
				issues,
				Issue{Source: works.SourceDLsite, Code: "DYNAMIC_FAILED", Message: parent.err.Error()},
			)
		} else {
			data = parent.data
		}
	}
	if data.Relations == nil {
		fallback, fetchErr := r.fetch(ctx, id, works.SourceASMRone, req.Locale, false)
		if fetchErr != nil {
			issues = append(
				issues,
				Issue{Source: works.SourceASMRone, Code: "BACKUP_FAILED", Message: fetchErr.Error()},
			)
		} else {
			data.Relations = fallback.Relations
			rejected.add(works.SourceASMRone, fallback.Rejected)
		}
	}
	data = chineseSnapshot(data)
	if ctx.Err() != nil {
		return nil, nil
	}
	if data.Relations == nil {
		issues = append(issues, rejected.unavailable(works.GroupRelations))
	} else if _, refusal := r.service.catalog.ImportRelationReport(id, *data.Relations); refusal != nil {
		if refusal.Kind == works.KindInternal {
			return issues, refusal
		}
		issues = append(issues, Issue{Group: works.GroupRelations, Code: refusal.Code, Message: refusal.Message})
	}
	for i := range issues {
		issues[i].Message = fmt.Sprintf("upstream %s: %s", id, issues[i].Message)
	}
	return issues, nil
}
