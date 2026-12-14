package dirrename

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Clementine33/preen/backend/internal/workset"
)

// TitleFilter removes segments enclosed by a literal start/end delimiter pair from {title}.
type TitleFilter struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// Common holds the naming template and title filters shared by all members.
type Common struct {
	Template     string        `json:"template"`
	TitleFilters []TitleFilter `json:"title_filters,omitempty"`
	// VoiceActorSeparator joins the voice actors of `{voice_actors}`; empty means
	// the default "、". Other placeholders hold one value and need none.
	VoiceActorSeparator string `json:"voice_actor_separator,omitempty"`
}

const (
	defaultActorSeparator = "、"
	maxTitleFilters       = 32
	maxTitleFilterRunes   = 16
)

func (c Common) actorSeparator() string {
	if c.VoiceActorSeparator == "" {
		return defaultActorSeparator
	}
	return c.VoiceActorSeparator
}

// validateCommon checks the template, title filters, and the separator, which
// ends up inside a directory name and so may not carry a character a name
// cannot hold.
func validateCommon(c Common) error {
	if err := validateTemplate(c.Template); err != nil {
		return err
	}
	if err := validateTitleFilters(c.TitleFilters); err != nil {
		return err
	}
	if utf8.RuneCountInString(c.VoiceActorSeparator) > 16 ||
		strings.ContainsFunc(c.VoiceActorSeparator, func(r rune) bool {
			return r < 32 || strings.ContainsRune(`<>:"/\|?*`, r)
		}) {
		return invalid("voice actor separator is too long or has a character a name cannot hold")
	}
	return nil
}

func validateTitleFilters(filters []TitleFilter) error {
	if len(filters) > maxTitleFilters {
		return invalid("too many title filters")
	}
	for _, f := range filters {
		if err := validateTitleFilter(f); err != nil {
			return err
		}
	}
	return nil
}

func validateTitleFilter(f TitleFilter) error {
	for _, s := range []string{f.Start, f.End} {
		if utf8.RuneCountInString(s) > maxTitleFilterRunes ||
			strings.ContainsFunc(s, func(r rune) bool { return r < 32 }) ||
			strings.TrimSpace(stripVariationSelectors(s)) == "" {
			return invalid("title filter delimiter is invalid")
		}
	}
	return nil
}

type storedCommon struct {
	Template            string          `json:"template"`
	TitleFilters        json.RawMessage `json:"title_filters,omitempty"`
	StripBracketedTitle bool            `json:"strip_bracketed_title,omitempty"`
	StripTildeTitle     bool            `json:"strip_tilde_title,omitempty"`
	StripBookTitle      bool            `json:"strip_book_title,omitempty"`
	VoiceActorSeparator string          `json:"voice_actor_separator,omitempty"`
}

func parseRawTitleFilters(raw json.RawMessage) ([]TitleFilter, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if bytes.Equal(trimmed, []byte("null")) {
		return nil, invalid("title_filters must be an array")
	}
	var filters []TitleFilter
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&filters); err != nil {
		return nil, invalid(err.Error())
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, invalid("unexpected trailing content")
	}
	return filters, nil
}

func expandLegacyFilters(sc storedCommon) []TitleFilter {
	var legacy []TitleFilter
	if sc.StripBracketedTitle {
		legacy = append(legacy, TitleFilter{Start: "【", End: "】"})
	}
	if sc.StripTildeTitle {
		legacy = append(legacy,
			TitleFilter{Start: "～", End: "～"},
			TitleFilter{Start: "~", End: "~"},
		)
	}
	if sc.StripBookTitle {
		legacy = append(legacy, TitleFilter{Start: "《", End: "》"})
	}
	return legacy
}

func deduplicateTitleFilters(filters []TitleFilter) []TitleFilter {
	if len(filters) == 0 {
		return nil
	}
	type filterKey struct{ start, end string }
	seen := make(map[filterKey]bool, len(filters))
	out := make([]TitleFilter, 0, len(filters))
	for _, f := range filters {
		k := filterKey{
			start: stripVariationSelectors(f.Start),
			end:   stripVariationSelectors(f.End),
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, f)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func decodeStoredCommon(sc storedCommon) (Common, error) {
	rawFilters, err := parseRawTitleFilters(sc.TitleFilters)
	if err != nil {
		return Common{}, err
	}
	if len(rawFilters) > maxTitleFilters {
		return Common{}, invalid("too many title filters")
	}
	for _, f := range rawFilters {
		if err := validateTitleFilter(f); err != nil {
			return Common{}, err
		}
	}
	legacy := expandLegacyFilters(sc)
	expanded := make([]TitleFilter, 0, len(legacy)+len(rawFilters))
	expanded = append(expanded, legacy...)
	expanded = append(expanded, rawFilters...)
	if len(expanded) > maxTitleFilters {
		return Common{}, invalid("too many title filters")
	}
	return Common{
		Template:            sc.Template,
		TitleFilters:        deduplicateTitleFilters(expanded),
		VoiceActorSeparator: sc.VoiceActorSeparator,
	}, nil
}

func decodeCommon(raw []byte) (Common, error) {
	var stored storedCommon
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&stored); err != nil {
		return Common{}, invalid(err.Error())
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return Common{}, invalid("unexpected trailing content")
	}
	return decodeStoredCommon(stored)
}

// Member records an exclusion for one folder.
type Member struct {
	MemberID string `json:"member_id"`
	Excluded bool   `json:"excluded"`
}

const draftSchemaVersion = 1

// Draft is the versioned, sparse rename configuration.
type Draft struct {
	SchemaVersion int      `json:"schema_version"`
	Common        Common   `json:"common"`
	Members       []Member `json:"members"`
}

func (*Task) SeedDraft(common json.RawMessage) ([]byte, string, int) {
	d := Draft{SchemaVersion: draftSchemaVersion, Common: Common{Template: "[{rj}] {title}"}, Members: []Member{}}
	if len(common) > 0 {
		if c, err := decodeCommon(common); err == nil && validateCommon(c) == nil {
			d.Common = c
		}
	}
	raw, _ := json.Marshal(d)
	return raw, workset.CanonicalJSONHash(raw), draftSchemaVersion
}

var _ workset.DraftReadTask = (*Task)(nil)

// ProjectDraft converts a stored draft to its current wire shape without
// mutating persisted records, hashes or versions.
func (*Task) ProjectDraft(raw []byte) ([]byte, error) {
	d, err := decodeDraft(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(d)
}

// ExcludeMembers marks the members excluded in a draft document and leaves
// the rest of it, the common section included, as it was.
func ExcludeMembers(raw []byte, ids []string) ([]byte, error) {
	d, err := decodeDraft(raw)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		i := slices.IndexFunc(d.Members, func(m Member) bool { return m.MemberID == id })
		if i < 0 {
			d.Members = append(d.Members, Member{MemberID: id, Excluded: true})
		} else {
			d.Members[i].Excluded = true
		}
	}
	return json.Marshal(d)
}

// decodeDraft reads a draft strictly. Drafts saved before per-folder names
// were removed may still carry a member "name": drafts are disposable, so it
// is dropped rather than refused.
func decodeDraft(raw []byte) (Draft, error) {
	var stored struct {
		SchemaVersion int          `json:"schema_version"`
		Common        storedCommon `json:"common"`
		Members       []struct {
			MemberID string `json:"member_id"`
			Excluded bool   `json:"excluded"`
			Name     string `json:"name,omitempty"`
		} `json:"members"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&stored); err != nil {
		return Draft{}, invalid(err.Error())
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return Draft{}, invalid("unexpected trailing content")
	}
	if stored.SchemaVersion != draftSchemaVersion {
		return Draft{SchemaVersion: stored.SchemaVersion}, workset.NewError(
			workset.ErrKindInvalidArgument,
			"UNSUPPORTED_SCHEMA_VERSION",
			"unsupported rename draft version",
			nil,
		)
	}
	common, err := decodeStoredCommon(stored.Common)
	if err != nil {
		return Draft{}, err
	}
	d := Draft{
		SchemaVersion: stored.SchemaVersion,
		Common:        common,
		Members:       make([]Member, 0, len(stored.Members)),
	}
	for _, m := range stored.Members {
		d.Members = append(d.Members, Member{MemberID: m.MemberID, Excluded: m.Excluded})
	}
	return d, nil
}

func invalid(message string) error {
	return workset.NewError(workset.ErrKindInvalidArgument, "INVALID_DRAFT", message, nil)
}

func (*Task) CommonSettings(raw []byte) (json.RawMessage, error) {
	d, err := decodeDraft(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(d.Common)
}
func (*Task) ApplyCommonSettings(raw []byte, common json.RawMessage) ([]byte, string, error) {
	d, err := decodeDraft(raw)
	if err != nil {
		return nil, "", err
	}
	c, err := decodeCommon(common)
	if err != nil {
		return nil, "", err
	}
	if err = validateCommon(c); err != nil {
		return nil, "", err
	}
	d.Common = c
	b, err := json.Marshal(d)
	return b, workset.CanonicalJSONHash(b), err
}
func (*Task) ValidateDraft(raw []byte, members []*workset.WorksetMember) error {
	d, err := decodeDraft(raw)
	if err != nil {
		return err
	}
	if err = validateCommon(d.Common); err != nil {
		return err
	}
	known := map[string]bool{}
	for _, m := range members {
		known[m.MemberID] = true
	}
	seen := map[string]bool{}
	for _, m := range d.Members {
		if !known[m.MemberID] || seen[m.MemberID] {
			return invalid("unknown or duplicate member")
		}
		seen[m.MemberID] = true
	}
	return nil
}
func (t *Task) NormalizeDraft(raw []byte, members []*workset.WorksetMember) ([]byte, string, int, error) {
	if err := t.ValidateDraft(raw, members); err != nil {
		return nil, "", 0, err
	}
	d, _ := decodeDraft(raw)
	d.Members = slices.DeleteFunc(d.Members, func(m Member) bool { return !m.Excluded })
	if d.Members == nil {
		d.Members = []Member{}
	}
	slices.SortFunc(d.Members, func(a, b Member) int { return strings.Compare(a.MemberID, b.MemberID) })
	b, err := json.Marshal(d)
	return b, workset.CanonicalJSONHash(b), draftSchemaVersion, err
}
func (t *Task) ValidateSessionInput(raw []byte, members []*workset.WorksetMember) error {
	return t.ValidateDraft(raw, members)
}

func tokens(template string) ([]string, error) {
	fields := []string{}
	for len(template) > 0 {
		i := strings.IndexAny(template, "{}")
		if i < 0 {
			break
		}
		if template[i] != '{' {
			return nil, invalid("unmatched template brace")
		}
		end := strings.IndexByte(template[i+1:], '}')
		if end < 0 {
			return nil, invalid("unmatched template brace")
		}
		key := template[i+1 : i+1+end]
		switch key {
		case "rj", "title", "circle", "voice_actors", "language", "release_date":
		default:
			return nil, invalid(fmt.Sprintf("unknown placeholder %q", key))
		}
		fields = append(fields, key)
		template = template[i+end+2:]
	}
	return fields, nil
}
func validateTemplate(template string) error {
	fields, err := tokens(template)
	if err != nil {
		return err
	}
	count := 0
	for _, key := range fields {
		if key == "rj" {
			count++
		}
	}
	if count != 1 {
		return invalid("template requires exactly one {rj}")
	}
	return nil
}
