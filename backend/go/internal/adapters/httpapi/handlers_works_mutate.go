package httpapi

import (
	"net/http"

	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/works"
)

// ==================== detail ====================

// sourceEntityResponse is one circle, voice actor or source tag.
type sourceEntityResponse struct {
	ID       string  `json:"id"`
	Source   string  `json:"source"`
	SourceID *string `json:"source_id"`
	Name     string  `json:"name"`
}

func toSourceEntityResponses(entities []works.SourceEntity) []sourceEntityResponse {
	out := make([]sourceEntityResponse, 0, len(entities))
	for _, entity := range entities {
		out = append(out, sourceEntityResponse{
			ID:       entity.ID,
			Source:   string(entity.Source),
			SourceID: entity.SourceID,
			Name:     entity.Name,
		})
	}
	return out
}

// editionResponse is one declared language edition.
type editionResponse struct {
	VersionRootRJ string  `json:"version_root_rj"`
	Language      string  `json:"language"`
	Label         *string `json:"label"`
	EditionID     *string `json:"edition_id"`
	DisplayOrder  int     `json:"display_order"`
}

// relationResponse is the resolved relation: what the catalog derived from the
// evidence, not the evidence itself.
type relationResponse struct {
	Role       *string `json:"role"        jsonschema:"enum=original,enum=parent,enum=child"`
	Language   *string `json:"language"`
	OriginalRJ *string `json:"original_rj"`
	ParentRJ   *string `json:"parent_rj"`
}

func toRelationResponse(relation works.ResolvedRelation) relationResponse {
	out := relationResponse{Language: relation.Language}
	if relation.Role != nil {
		role := string(*relation.Role)
		out.Role = &role
	}
	if relation.OriginalID != nil {
		original := string(*relation.OriginalID)
		out.OriginalRJ = &original
	}
	if relation.ParentID != nil {
		parent := string(*relation.ParentID)
		out.ParentRJ = &parent
	}
	return out
}

// copyResponse is one directory bound to a work.
type copyResponse struct {
	CopyID    string `json:"copy_id"`
	LibraryID string `json:"library_id"`
	RelPath   string `json:"rel_path"`
	// DirID is the directory's navigation id (library.DirID), the folder
	// page's address; "" when the library is no longer known.
	DirID string `json:"dir_id"`
}

// treeNodeResponse is one work number in the edition tree.
type treeNodeResponse struct {
	RJ        string           `json:"rj"`
	Role      string           `json:"role"       jsonschema:"enum=,enum=original,enum=parent,enum=child,enum=edition_page,enum=translation"`
	IsWork    bool             `json:"is_work"`
	Held      bool             `json:"held"`
	Language  *string          `json:"language"`
	Relation  relationResponse `json:"relation"`
	SourceURL *string          `json:"source_url"`
}

// editionSlotResponse is one language line of the edition tree.
type editionSlotResponse struct {
	Language     string             `json:"language"`
	Label        *string            `json:"label"`
	Held         bool               `json:"held"`
	Root         treeNodeResponse   `json:"root"`
	Translations []treeNodeResponse `json:"translations"`
}

func toTreeNode(node works.TreeNode) treeNodeResponse {
	return treeNodeResponse{RJ: string(node.RJ), Role: node.Role, IsWork: node.IsWork, Held: node.Held,
		Language: node.Language, Relation: toRelationResponse(node.Relation), SourceURL: node.SourceURL}
}

func toEditionTree(slots []works.EditionSlot) []editionSlotResponse {
	out := make([]editionSlotResponse, 0, len(slots))
	for _, slot := range slots {
		translations := make([]treeNodeResponse, 0, len(slot.Translations))
		for _, node := range slot.Translations {
			translations = append(translations, toTreeNode(node))
		}
		out = append(out, editionSlotResponse{
			Language: slot.Language, Label: slot.Label, Held: slot.Held,
			Root: toTreeNode(slot.Root), Translations: translations,
		})
	}
	return out
}

// workDetailResponse is everything the detail endpoint answers with.
type workDetailResponse struct {
	workSummaryResponse

	TitleLanguage    *string                   `json:"title_language"`
	SourceURL        *string                   `json:"source_url"`
	SampleCoverURL   *string                   `json:"sample_cover_url"`
	SeriesID         *string                   `json:"series_id"`
	SeriesName       *string                   `json:"series_name"`
	VoiceActors      []sourceEntityResponse    `json:"voice_actors"`
	SourceTags       []sourceEntityResponse    `json:"source_tags"`
	Note             string                    `json:"note"`
	Editions         []editionResponse         `json:"language_editions"`
	Relation         relationResponse          `json:"relation"`
	RelationWarnings []relationWarningResponse `json:"relation_warnings"`
	RelationNodes    []treeNodeResponse        `json:"relation_nodes"`
	// EditionTree is the resolved JPN / CHI_HANS / CHI_HANT lines, empty when
	// the work has no edition besides itself.
	EditionTree   []editionSlotResponse `json:"edition_tree"`
	Copies        []copyResponse        `json:"copies"`
	CollectionIDs []string              `json:"collection_ids"`
	// Listening shadows the embedded summary's digest: the detail carries the
	// rows themselves.
	Listening []listeningResponse `json:"listening"`
}

// toWorkDetail renders the detail; dirID names the folder of one copy.
func toWorkDetail(detail *works.WorkDetail, dirID func(works.Copy) string) workDetailResponse {
	out := workDetailResponse{
		workSummaryResponse: toWorkSummary(detail.WorkSummary),
		TitleLanguage:       detail.TitleLanguage,
		SourceURL:           detail.SourceURL,
		SampleCoverURL:      detail.SampleCoverURL,
		SeriesID:            detail.SeriesID,
		SeriesName:          detail.SeriesName,
		VoiceActors:         toSourceEntityResponses(detail.VoiceActors),
		SourceTags:          toSourceEntityResponses(detail.SourceTags),
		Note:                detail.Note,
		Editions:            make([]editionResponse, 0, len(detail.Editions)),
		Relation:            toRelationResponse(detail.Relation),
		RelationWarnings:    make([]relationWarningResponse, 0, len(detail.RelationWarnings)),
		RelationNodes:       make([]treeNodeResponse, 0, len(detail.RelationNodes)),
		EditionTree:         toEditionTree(detail.EditionTree),
		Copies:              make([]copyResponse, 0, len(detail.Copies)),
		CollectionIDs:       append([]string{}, detail.CollectionIDs...),
		Listening:           make([]listeningResponse, 0, len(detail.Listening)),
	}
	for _, warning := range detail.RelationWarnings {
		out.RelationWarnings = append(out.RelationWarnings, relationWarningResponse{
			Code:    warning.Code,
			WorkID:  string(warning.WorkID),
			Message: warning.Message,
		})
	}
	for _, node := range detail.RelationNodes {
		out.RelationNodes = append(out.RelationNodes, toTreeNode(node))
	}
	for _, row := range detail.Listening {
		out.Listening = append(out.Listening, toListening(row))
	}
	for _, edition := range detail.Editions {
		out.Editions = append(out.Editions, editionResponse{
			VersionRootRJ: string(edition.VersionRootRJ),
			Language:      edition.Language,
			Label:         edition.Label,
			EditionID:     edition.EditionID,
			DisplayOrder:  edition.DisplayOrder,
		})
	}
	for _, workCopy := range detail.Copies {
		out.Copies = append(out.Copies, copyResponse{
			CopyID:    workCopy.ID,
			LibraryID: workCopy.LibraryID,
			RelPath:   workCopy.RelPath,
			DirID:     dirID(workCopy),
		})
	}
	return out
}

// getWork answers one work in full.
func (s *Server) getWork(w http.ResponseWriter, r *http.Request) {
	service, ok := s.catalog(w)
	if !ok {
		return
	}
	code, ok := s.workPath(w, r)
	if !ok {
		return
	}
	detail, refusal := service.Detail(code)
	if refusal != nil {
		writeWorksError(w, refusal)
		return
	}
	out := toWorkDetail(detail, func(c works.Copy) string {
		if c.LibraryRoot == "" {
			return ""
		}
		return library.DirID(c.LibraryID, c.LibraryRoot, c.RelPath)
	})
	if cover := detail.LocalCover; cover != nil {
		out.LocalCover = s.localCover(*cover)
	}
	writeJSON(w, http.StatusOK, out)
}

// getWorkContent answers one work's file manifest (ADR 0013). The response
// is the works.Content itself: its types carry the manifest's JSON contract.
func (s *Server) getWorkContent(w http.ResponseWriter, r *http.Request) {
	service, ok := s.catalog(w)
	if !ok {
		return
	}
	code, ok := s.workPath(w, r)
	if !ok {
		return
	}
	content, refusal := service.Content(code)
	if refusal != nil {
		writeWorksError(w, refusal)
		return
	}
	writeJSON(w, http.StatusOK, toWorkContentResponse(content))
}

// ==================== metadata import ====================

// appliedGroupResponse is one group that was written.
type appliedGroupResponse struct {
	DataGroup string `json:"data_group"`
	DLCount   *int   `json:"dl_count,omitempty"`
}

// ignoredGroupResponse is one group that was valid but not written.
type ignoredGroupResponse struct {
	DataGroup string `json:"data_group"`
	Reason    string `json:"reason"`
	Message   string `json:"message"`
}

// warningResponse is one accepted disagreement the caller should know about.
type warningResponse struct {
	Code    string `json:"code"`
	WorkID  string `json:"work_id,omitempty"`
	Message string `json:"message"`
}

// importResponse separates what was written, what was valid but skipped, and
// what was written with a caveat. The three never overlap in meaning: a group
// in ignored was not written, a group in warnings was.
type importResponse struct {
	Applied  []appliedGroupResponse `json:"applied"`
	Ignored  []ignoredGroupResponse `json:"ignored"`
	Warnings []warningResponse      `json:"warnings"`
}

// putWorkMetadata imports one submission's data groups.
func (s *Server) putWorkMetadata(w http.ResponseWriter, r *http.Request) {
	service, ok := s.catalog(w)
	if !ok {
		return
	}
	code, ok := s.workPath(w, r)
	if !ok {
		return
	}
	var req workMetadataImportRequest
	if decodeErr := decodeJSON(w, r, &req); decodeErr != nil {
		writeDecodeError(w, decodeErr, "invalid metadata payload")
		return
	}
	outcome, refusal := service.Import(code, req.toWorks())
	if refusal != nil {
		writeWorksError(w, refusal)
		return
	}
	writeJSON(w, http.StatusOK, toImportResponse(outcome))
}

func toImportResponse(outcome works.ImportOutcome) importResponse {
	out := importResponse{
		Applied:  make([]appliedGroupResponse, 0, len(outcome.Applied)),
		Ignored:  make([]ignoredGroupResponse, 0, len(outcome.Ignored)),
		Warnings: make([]warningResponse, 0, len(outcome.Warnings)),
	}
	for _, applied := range outcome.Applied {
		out.Applied = append(out.Applied, appliedGroupResponse{
			DataGroup: string(applied.DataGroup),
			DLCount:   applied.DLCount,
		})
	}
	for _, ignored := range outcome.Ignored {
		out.Ignored = append(out.Ignored, ignoredGroupResponse{
			DataGroup: string(ignored.DataGroup),
			Reason:    ignored.Reason,
			Message:   ignored.Message,
		})
	}
	for _, warning := range outcome.Warnings {
		out.Warnings = append(out.Warnings, warningResponse{
			Code:    warning.Code,
			WorkID:  string(warning.WorkID),
			Message: warning.Message,
		})
	}
	return out
}

// ==================== user data ====================

// userDataResponse is the personal data of one work.
type userDataResponse struct {
	Rating   *int   `json:"rating"`
	Favorite bool   `json:"favorite"`
	Note     string `json:"note"`
}

// patchWorkUserData applies a partial personal-data update. A field the request
// does not mention keeps its value; an explicit null rating clears it.
func (s *Server) patchWorkUserData(w http.ResponseWriter, r *http.Request) {
	service, ok := s.catalog(w)
	if !ok {
		return
	}
	code, ok := s.workPath(w, r)
	if !ok {
		return
	}
	var req workUserDataPatchRequest
	if decodeErr := decodeJSON(w, r, &req); decodeErr != nil {
		writeDecodeError(w, decodeErr, "invalid user data payload")
		return
	}
	data, refusal := service.PatchUserData(code, req.toWorks())
	if refusal != nil {
		writeWorksError(w, refusal)
		return
	}
	writeJSON(w, http.StatusOK, userDataResponse{Rating: data.Rating, Favorite: data.Favorite, Note: data.Note})
}

// putWorkUserTags replaces the work's user tags with exactly the given set.
func (s *Server) putWorkUserTags(w http.ResponseWriter, r *http.Request) {
	service, ok := s.catalog(w)
	if !ok {
		return
	}
	code, ok := s.workPath(w, r)
	if !ok {
		return
	}
	var req workUserTagsRequest
	if decodeErr := decodeJSON(w, r, &req); decodeErr != nil {
		writeDecodeError(w, decodeErr, "invalid user tag payload")
		return
	}
	tags, refusal := service.ReplaceUserTags(code, works.UserTagsRequest{TagIDs: req.TagIDs})
	if refusal != nil {
		writeWorksError(w, refusal)
		return
	}
	writeJSON(w, http.StatusOK, userTagListResponse{UserTags: toUserTagResponses(tags)})
}

// ==================== user tags ====================

// userTagRequest is the create/rename payload.
type userTagRequest struct {
	Name string `json:"name"`
}

// listUserTags answers every user tag.
func (s *Server) listUserTags(w http.ResponseWriter, r *http.Request) {
	service, ok := s.catalog(w)
	if !ok {
		return
	}
	tags, refusal := service.UserTags()
	if refusal != nil {
		writeWorksError(w, refusal)
		return
	}
	writeJSON(w, http.StatusOK, userTagListResponse{UserTags: toUserTagResponses(tags)})
}

// createUserTag creates a tag, or answers with the existing one when the name
// is already taken: creating by name is idempotent, so a caller never has to
// look a tag up before using it.
func (s *Server) createUserTag(w http.ResponseWriter, r *http.Request) {
	service, ok := s.catalog(w)
	if !ok {
		return
	}
	var req userTagRequest
	if decodeErr := decodeJSON(w, r, &req); decodeErr != nil {
		writeDecodeError(w, decodeErr, "invalid user tag payload")
		return
	}
	tag, refusal := service.CreateUserTag(req.Name)
	if refusal != nil {
		writeWorksError(w, refusal)
		return
	}
	writeJSON(w, http.StatusOK, userTagResponse{ID: tag.ID, Name: tag.Name})
}

// patchUserTag renames one tag.
func (s *Server) patchUserTag(w http.ResponseWriter, r *http.Request) {
	service, ok := s.catalog(w)
	if !ok {
		return
	}
	var req userTagRequest
	if decodeErr := decodeJSON(w, r, &req); decodeErr != nil {
		writeDecodeError(w, decodeErr, "invalid user tag payload")
		return
	}
	tag, refusal := service.RenameUserTag(r.PathValue("id"), req.Name)
	if refusal != nil {
		writeWorksError(w, refusal)
		return
	}
	writeJSON(w, http.StatusOK, userTagResponse{ID: tag.ID, Name: tag.Name})
}

// deleteUserTag removes one tag and its relations, leaving every work alone.
func (s *Server) deleteUserTag(w http.ResponseWriter, r *http.Request) {
	service, ok := s.catalog(w)
	if !ok {
		return
	}
	if refusal := service.DeleteUserTag(r.PathValue("id")); refusal != nil {
		writeWorksError(w, refusal)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ==================== deletion ====================

// deleteWork permanently removes one work, at most.
func (s *Server) deleteWork(w http.ResponseWriter, r *http.Request) {
	service, ok := s.catalog(w)
	if !ok {
		return
	}
	code, ok := s.workPath(w, r)
	if !ok {
		return
	}
	if refusal := service.Delete(code); refusal != nil {
		writeWorksError(w, refusal)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
