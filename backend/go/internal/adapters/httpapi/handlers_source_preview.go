package httpapi

import (
	"errors"
	"net/http"

	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

// previewNameResponse is one voice actor or source tag of a Source Preview,
// which has no catalog id.
type previewNameResponse struct {
	Name string `json:"name"`
}

// sourcePreviewResponse is the GET /api/v1/dlsite/{rj} payload.
type sourcePreviewResponse struct {
	RJ            string                `json:"rj"`
	Title         string                `json:"title"`
	TitleLanguage *string               `json:"title_language"`
	Circle        *string               `json:"circle"`
	Language      *string               `json:"language"`
	ReleaseDate   *string               `json:"release_date"`
	CoverURL      *string               `json:"cover_url"`
	VoiceActors   []previewNameResponse `json:"voice_actors"`
	SourceTags    []previewNameResponse `json:"source_tags"`
	Relation      relationResponse      `json:"relation"`
	EditionTree   []editionSlotResponse `json:"edition_tree"`
}

func toPreviewNames(entities []works.EntityInput) []previewNameResponse {
	out := make([]previewNameResponse, 0, len(entities))
	for _, entity := range entities {
		out = append(out, previewNameResponse{Name: entity.Name})
	}
	return out
}

// getSourcePreview answers DLsite's description of a number, collected or not.
// It never answers 429. See docs/api/works.md#source-preview.
func (s *Server) getSourcePreview(w http.ResponseWriter, r *http.Request) {
	if s.deps.Previews == nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "source previews are not configured")
		return
	}
	code, ok := s.workPath(w, r)
	if !ok {
		return
	}
	preview, err := s.deps.Previews.Preview(r.Context(), code)
	switch {
	case errors.Is(err, refresh.ErrSourceWorkNotFound):
		writeError(w, http.StatusNotFound, "SOURCE_WORK_NOT_FOUND", "DLsite has no such work number")
		return
	case errors.Is(err, refresh.ErrSourceUnavailable):
		failed(w, err)
		writeError(w, http.StatusServiceUnavailable, "SOURCE_UNAVAILABLE", "DLsite data is unavailable right now")
		return
	case err != nil:
		failed(w, err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "the preview could not be completed")
		return
	}
	out := sourcePreviewResponse{
		RJ:            string(preview.WorkCode),
		TitleLanguage: preview.Core.TitleLanguage,
		Title:         *preview.Core.Title,
		Language:      preview.Core.Language,
		ReleaseDate:   preview.Core.ReleaseDate,
		CoverURL:      preview.Core.CoverURL,
		VoiceActors:   toPreviewNames(preview.Core.VoiceActors),
		SourceTags:    toPreviewNames(preview.Core.Tags),
		Relation:      toRelationResponse(preview.Relation),
		EditionTree:   toEditionTree(preview.EditionTree),
	}
	if preview.Core.Circle != nil {
		out.Circle = &preview.Core.Circle.Name
	}
	writeJSON(w, http.StatusOK, out)
}
