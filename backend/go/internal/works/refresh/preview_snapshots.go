package refresh

import (
	"context"
	"log/slog"
	"time"

	"github.com/Clementine33/preen/backend/internal/works"
)

// previewValidity is how long a Preview Snapshot may be used after its fetch.
const previewValidity = 7 * 24 * time.Hour

// previewSaveLimit keeps a busy database from using up a preview's time.
const previewSaveLimit = 500 * time.Millisecond

// PreviewSnapshots reads the snapshot a Source Preview kept for a number and
// tag language, if one was fetched after the given time.
type PreviewSnapshots interface {
	PreviewSnapshot(
		ctx context.Context, id works.WorkCode, locale string, after time.Time,
	) (data Snapshot, found bool, err error)
}

// usablePreviews lets only a missing-only refresh use Preview Snapshots; the
// other modes ask for current data.
func (s *Service) usablePreviews(mode Mode) PreviewSnapshots {
	if mode == FillMissing {
		return s.states
	}
	return nil
}

// keptSnapshot reads a valid Preview Snapshot. A failed read counts as none.
func keptSnapshot(
	ctx context.Context, store PreviewSnapshots, id works.WorkCode, locale string,
) (Snapshot, bool) {
	data, found, err := store.PreviewSnapshot(ctx, id, locale, time.Now().Add(-previewValidity))
	if err != nil {
		slog.Warn("preview snapshot read failed", "rj", id, "err", err)
		return Snapshot{}, false
	}
	return data, found && hasTitle(data)
}

func hasTitle(data Snapshot) bool {
	return data.Core != nil && data.Core.Title != nil && *data.Core.Title != ""
}

// keepingSource keeps each usable static snapshot as soon as it is fetched.
type keepingSource struct {
	DLsite

	store PreviewStore
}

func (s keepingSource) FetchStatic(ctx context.Context, id works.WorkCode, locale string) (Snapshot, error) {
	data, err := s.DLsite.FetchStatic(ctx, id, locale)
	if err == nil && !data.Unsettled {
		s.save(ctx, id, locale, data)
	}
	return data, err
}

// save outlives the request, so a late answer is not lost. A failure is only logged.
func (s keepingSource) save(ctx context.Context, id works.WorkCode, locale string, data Snapshot) {
	if !hasTitle(data) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), previewSaveLimit)
	defer cancel()
	if err := s.store.SavePreviewSnapshot(ctx, id, locale, data, time.Now().Add(-previewValidity)); err != nil {
		slog.Warn("preview snapshot write failed", "rj", id, "err", err)
	}
}
