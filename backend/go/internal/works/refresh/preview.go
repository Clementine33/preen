package refresh

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/workset"
)

// A preview answers within previewLimit. Its requests stop earlier, which leaves
// time to answer with what was retrieved.
const (
	previewLimit       = 5 * time.Second
	previewSourceLimit = previewLimit - previewSaveLimit
)

var (
	// ErrSourceWorkNotFound means DLsite answered that it has no such number.
	ErrSourceWorkNotFound = errors.New("DLsite has no such work number")
	// ErrSourceUnavailable means DLsite gave no usable answer in time.
	ErrSourceUnavailable = errors.New("DLsite data could not be retrieved")
)

// PreviewStore is what a Source Preview reads and writes.
type PreviewStore interface {
	PreviewSnapshots
	// SavePreviewSnapshot replaces one snapshot unless a newer one is kept, and
	// deletes every snapshot fetched at or before expired.
	SavePreviewSnapshot(
		ctx context.Context, id works.WorkCode, locale string, data Snapshot, expired time.Time,
	) error
	// PreviewRelations resolves the submission's relations and edition tree
	// against the catalog as it is now, as if they were imported, writing nothing.
	PreviewRelations(context.Context, *works.ValidatedImport) (works.ResolvedRelation, []works.EditionSlot, error)
	GetCommonSettings(operationType string) (*workset.CommonSettings, error)
}

// Preview is what a refresh would import for one number, without importing it.
type Preview struct {
	WorkCode    works.WorkCode
	Core        works.CoreGroup
	Relation    works.ResolvedRelation
	EditionTree []works.EditionSlot
}

// Previewer answers Source Previews. It writes nothing but Preview Snapshots.
type Previewer struct {
	store  PreviewStore
	source keepingSource
}

// NewPreviewer takes a source that fails at once while DLsite is cooling down.
func NewPreviewer(store PreviewStore, dlsite DLsite) *Previewer {
	return &Previewer{store: store, source: keepingSource{DLsite: dlsite, store: store}}
}

// Preview describes one number, collected or not. Besides storage failures it
// fails with ErrSourceWorkNotFound or ErrSourceUnavailable.
func (p *Previewer) Preview(ctx context.Context, id works.WorkCode) (Preview, error) {
	ctx, cancel := context.WithTimeout(ctx, previewLimit)
	defer cancel()
	sourceCtx, cancelSource := context.WithTimeout(ctx, previewSourceLimit)
	defer cancelSource()

	locale, err := p.locale()
	if err != nil {
		return Preview{}, err
	}
	run := &refreshRun{service: &Service{dlsite: p.source}, previews: p.store}
	tagged, err := run.fetch(sourceCtx, id, works.SourceDLsite, locale, true)
	if errors.Is(err, ErrSourceWorkNotFound) {
		return Preview{}, err
	}
	if err != nil {
		return Preview{}, unavailable(err)
	}
	data, err := supportedSnapshot(ctx, id, tagged.ImportRequest, nil)
	if err != nil {
		return Preview{}, unavailable(err)
	}
	if data.Core == nil {
		return Preview{}, unavailable(fmt.Errorf("%s has no usable description", id))
	}
	core := *data.Core
	data.Core = &core
	valid, refusal := works.ValidateImport(id, data)
	if refusal != nil {
		return Preview{}, unavailable(refusal)
	}
	out := Preview{WorkCode: id}
	out.Relation, out.EditionTree, err = p.store.PreviewRelations(ctx, valid)
	if err != nil && ctx.Err() != nil {
		return Preview{}, unavailable(err)
	}
	if err != nil {
		return Preview{}, err
	}
	if err := run.localized(sourceCtx, id, &data, locale, out.Relation, true); err != nil {
		return Preview{}, unavailable(err)
	}
	if circleErr := run.originalCircle(sourceCtx, id, data.Core, out.Relation); circleErr != nil {
		slog.Warn("preview circle unavailable", "rj", id, "err", circleErr)
		data.Core.Circle = nil
	}
	selected, refusal := works.ValidateImport(id, works.ImportRequest{Core: data.Core})
	if refusal != nil {
		return Preview{}, unavailable(refusal)
	}
	out.Core = *selected.Core
	if out.Core.Language == nil {
		out.Core.Language = out.Relation.Language
	}
	out.EditionTree = p.dropUnlisted(sourceCtx, out, valid.Editions, tagged, locale)
	return out, nil
}

// locale is the deployment's tag language.
func (p *Previewer) locale() (string, error) {
	stored, err := p.store.GetCommonSettings(Kind)
	if err != nil {
		return "", err
	}
	if stored == nil {
		return defaults().Locale, nil
	}
	return commonFrom([]byte(stored.Settings)).Locale, nil
}

// dropUnlisted hides the tree's unlisted Chinese edition pages. The check's
// result is kept with the work's snapshot; a failed check hides nothing.
func (p *Previewer) dropUnlisted(
	ctx context.Context, preview Preview, editions *works.EditionsGroup, tagged Snapshot, locale string,
) []works.EditionSlot {
	pages := []works.WorkCode{}
	for _, slot := range preview.EditionTree {
		if slot.IsChinesePage() {
			pages = append(pages, slot.Root.RJ)
		}
	}
	if editions == nil || len(pages) == 0 {
		return preview.EditionTree
	}
	if slices.ContainsFunc(pages, func(page works.WorkCode) bool { _, known := tagged.Listed[page]; return !known }) {
		found, err := p.source.FetchDynamic(ctx, pages, locale)
		if err != nil {
			slog.Warn("preview edition page check failed", "rj", preview.WorkCode, "err", err)
			return preview.EditionTree
		}
		tagged.Listed = map[works.WorkCode]bool{}
		for _, page := range pages {
			_, tagged.Listed[page] = found[page]
		}
		if !tagged.Unsettled {
			p.source.save(ctx, preview.WorkCode, locale, tagged)
		}
	}
	items := slices.Clone(editions.Items)
	for i := range items {
		if listed, known := tagged.Listed[items[i].VersionRootRJ]; known {
			items[i].Listed = &listed
		}
	}
	return works.DropUnlistedPages(preview.EditionTree, preview.WorkCode, preview.Relation.ParentID, items)
}

// unavailable keeps only the cause's text: a later empty answer does not mean
// the previewed number is unknown.
func unavailable(err error) error {
	return fmt.Errorf("%w: %s", ErrSourceUnavailable, err.Error())
}
