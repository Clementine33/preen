package refresh

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/Clementine33/preen/backend/internal/works"
)

// refreshRun shares source responses and upstream imports within one refresh.
type refreshRun struct {
	service *Service
	// previews is set only when the run may use Preview Snapshots.
	previews  PreviewSnapshots
	snapshots sync.Map
	dynamic   map[works.WorkCode]works.ImportRequest
	parents   map[works.WorkCode]parentReport
	upstream  sync.Mutex
	finished  map[works.WorkCode][]Issue
}

type snapshotKey struct {
	id     works.WorkCode
	source works.Source
	locale string
}

type snapshotFetch struct {
	ready chan struct{}
	data  Snapshot
	err   error
}

// fetch reads one static snapshot, shared within the run. With kept, a valid
// Preview Snapshot answers instead of DLsite; its relations must not be imported.
func (r *refreshRun) fetch(
	ctx context.Context,
	id works.WorkCode,
	source works.Source,
	locale string,
	kept bool,
) (Snapshot, error) {
	if kept && r.previews != nil && source == works.SourceDLsite {
		if data, ok := keptSnapshot(ctx, r.previews, id, locale); ok {
			return data, nil
		}
	}
	key := snapshotKey{id: id, source: source, locale: locale}
	call := &snapshotFetch{ready: make(chan struct{})}
	actual, loaded := r.snapshots.LoadOrStore(key, call)
	if loaded {
		call = actual.(*snapshotFetch) //nolint:errcheck // Only snapshotFetch values are stored in this map.
	} else {
		if source == works.SourceDLsite {
			call.data, call.err = r.service.dlsite.FetchStatic(ctx, id, locale)
		} else {
			call.data, call.err = r.service.backup.FetchASMR(ctx, id, locale)
		}
		close(call.ready)
	}
	select {
	case <-ctx.Done():
		return Snapshot{}, ctx.Err()
	case <-call.ready:
		data := call.data
		if data.Core != nil {
			core := *data.Core
			data.Core = &core
		}
		return data, call.err
	}
}

func titleLanguage(core *works.ImportCore, relation works.ResolvedRelation) *string {
	if relation.EditionLanguage != nil && works.IsTreeSlot(*relation.EditionLanguage) {
		return relation.EditionLanguage
	}
	if relation.Role == nil || *relation.Role != works.RoleOriginal {
		return nil
	}
	if !slices.Contains(core.Options, works.TreeLanguageJapanese) && chineseLanguage(core.Language) {
		return core.Language
	}
	return new(works.TreeLanguageJapanese)
}

// localized takes the description from the effective edition locale.
// The complete list and the tags stay with the first fetch.
func (r *refreshRun) localized(
	ctx context.Context,
	id works.WorkCode,
	data *works.ImportRequest,
	tagLocale string,
	relation works.ResolvedRelation,
	kept bool,
) error {
	locale := tagLocale
	language := titleLanguage(data.Core, relation)
	if language != nil {
		switch *language {
		case "CHI_HANS":
			locale = "zh-cn"
		case "CHI_HANT":
			locale = "zh-tw"
		case works.TreeLanguageJapanese:
			locale = "ja-jp"
		}
	}
	if locale != tagLocale {
		localized, err := r.fetch(ctx, id, works.Source(data.Core.Source), locale, kept)
		if err != nil {
			return err
		}
		if localized.Core == nil {
			return fmt.Errorf("%s has no description for %s", id, locale)
		}
		localized.Core.Tags = data.Core.Tags
		data.Core = localized.Core
	}
	if data.Core.Title == nil || *data.Core.Title == "" {
		return fmt.Errorf("%s has no title for %s", id, locale)
	}
	data.Core.TitleLanguage = language
	return nil
}

func (r *refreshRun) originalCircle(
	ctx context.Context,
	self works.WorkCode,
	core *works.ImportCore,
	relation works.ResolvedRelation,
) error {
	if relation.Role == nil {
		return nil
	}
	report := &works.ImportRelations{}
	switch {
	case *relation.Role == works.RoleOriginal:
		if !chineseLanguage(core.TitleLanguage) {
			return nil
		}
		report.OriginalRJ = new(string(self))
	case relation.OriginalID != nil:
		report.OriginalRJ = new(string(*relation.OriginalID))
	case relation.ParentID != nil:
		report.ParentRJ = new(string(*relation.ParentID))
	default:
		// No upstream is known, so this work's own circle may be its translator.
		core.Circle = nil
		return nil
	}
	seen := map[works.WorkCode]bool{self: *relation.Role != works.RoleOriginal}
	for {
		raw := report.OriginalRJ
		if raw == nil {
			raw = report.ParentRJ
		}
		if raw == nil {
			return fmt.Errorf("translation has no reported upstream work")
		}
		id, ok := works.ParseWorkCode(*raw)
		if !ok || seen[id] {
			return fmt.Errorf("invalid or cyclic original reference %s", *raw)
		}
		seen[id] = true
		original, err := r.fetch(ctx, id, works.Source(core.Source), "ja-jp", true)
		if err != nil {
			return fmt.Errorf("original %s: %w", id, err)
		}
		if id != self &&
			(original.Relations == nil || report.OriginalRJ != nil && original.Relations.Role != "original") {
			return fmt.Errorf("original %s has no confirmed original report", id)
		}
		if id == self || original.Relations.Role == "original" {
			if original.Core == nil || original.Core.Circle == nil {
				return fmt.Errorf("original %s has no confirmed original circle", id)
			}
			core.Circle = original.Core.Circle
			return nil
		}
		report = original.Relations
	}
}

func chineseLanguage(language *string) bool {
	return language != nil && (*language == "CHI_HANS" || *language == "CHI_HANT")
}

// filterEditionGroups keeps Chinese translation reports and all three edition slots.
func filterEditionGroups(data works.ImportRequest) works.ImportRequest {
	if data.Relations != nil && data.Relations.Role != "original" && !chineseLanguage(data.Relations.Language) {
		data.Relations = nil
	}
	if data.Editions != nil {
		editions := *data.Editions
		editions.Items = []works.ImportEditionItem{}
		for _, item := range data.Editions.Items {
			if works.IsTreeSlot(item.Language) {
				editions.Items = append(editions.Items, item)
			}
		}
		data.Editions = &editions
	}

	return data
}

// A Japanese parent is supported only when the static list confirms the same
// Chinese original. A dynamic-only refresh reuses the accepted list.
func supportedSnapshot(
	ctx context.Context,
	id works.WorkCode,
	data works.ImportRequest,
	states States,
) (works.ImportRequest, error) {
	filtered := filterEditionGroups(data)
	report := data.Relations
	if report == nil || report.Source != string(works.SourceDLsite) || report.Role != "parent" ||
		report.Language == nil || *report.Language != works.TreeLanguageJapanese ||
		report.OriginalRJ == nil || report.ParentRJ != nil {
		return filtered, nil
	}
	root, ok := works.ParseWorkCode(*report.OriginalRJ)
	if !ok || root == id {
		return filtered, nil
	}
	var fact works.EditionEvidence
	in := &works.ValidatedImport{Target: id}
	if filtered.Editions != nil {
		valid, refusal := works.ValidateImport(id, works.ImportRequest{Editions: filtered.Editions})
		if refusal != nil {
			return filtered, nil
		}
		in = valid
		fact = valid.Editions.Evidence
	}
	if states != nil {
		ev, err := states.SnapshotEvidence(ctx, in)
		if err != nil {
			return filtered, err
		}
		fact = ev.Editions[id]
	}
	if fact.FirstRJ == root && fact.Language == works.TreeLanguageJapanese && chineseLanguage(&fact.FirstLanguage) {
		filtered.Relations = report
	}
	return filtered, nil
}
