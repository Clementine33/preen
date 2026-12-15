package refresh

import (
	"context"
	"log/slog"
	"maps"
	"slices"

	"github.com/Clementine33/preen/backend/internal/works"
)

// checkEditionPages records which Chinese edition pages of the refreshed works
// DLsite has, by their presence in the dynamic answer alone; nothing else about
// those pages is imported. A failed batch keeps its stored values. Only storage
// errors are returned; a cancelled refresh checks nothing.
func (s *Service) checkEditionPages(ctx context.Context, ids []works.WorkCode, locale string) error {
	if ctx.Err() != nil {
		return nil
	}
	pages, err := s.states.ChineseEditionPages(ctx, ids)
	if err != nil {
		return err
	}
	for batch := range slices.Chunk(pages, dynamicBatch) {
		found, err := s.dlsite.FetchDynamic(ctx, batch, locale)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			slog.Warn("edition page check failed", "page_count", len(batch), "err", err)
			continue
		}
		if err := s.states.SetEditionPagesListed(ctx, batch, slices.Collect(maps.Keys(found))); err != nil {
			return err
		}
	}
	return nil
}
