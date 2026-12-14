package dirrename_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Clementine33/preen/backend/internal/dirrename"
	"github.com/Clementine33/preen/backend/internal/workset"
)

func planSingleTitle(t *testing.T, title string, filters []dirrename.TitleFilter) dirrename.Outcome {
	t.Helper()
	source := "RJ000001 old"
	m := &workset.WorksetMember{MemberID: "m", RelPath: source, FolderPath: "/library/" + source}
	values := map[string]string{"title": title}
	task := dirrename.New(
		namedCatalog{map[string]dirrename.Work{m.FolderPath: {Code: "RJ00000001", Values: values}}},
		func(context.Context, string) (dirrename.Directory, error) {
			return dirrename.Directory{source: {Directory: true}}, nil
		},
	)
	draft, err := json.Marshal(dirrename.Draft{
		SchemaVersion: 1,
		Common: dirrename.Common{
			Template:     "[{rj}] {title}",
			TitleFilters: filters,
		},
		Members: []dirrename.Member{},
	})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := task.PlanSession(t.Context(), workset.PlanSessionInput{
		LibraryRoot: "/library",
		RawDraft:    draft,
		Members:     []*workset.WorksetMember{m},
	})
	if err != nil {
		t.Fatal(err)
	}
	var o dirrename.Outcome
	if err = json.Unmarshal(plan.Units[0].Payload, &o); err != nil {
		t.Fatal(err)
	}
	if values["title"] != title {
		t.Fatal("changed catalog metadata")
	}
	health, err := task.EvaluateRevision(context.Background(), workset.RevisionFacts{Detail: detail(plan)})
	if err != nil || health.InputMoved {
		t.Fatalf("freshness does not reuse filters: %+v %v", health, err)
	}
	return o
}

func TestTitleFiltersMatchCollapseWhitespaceAndGuardEmptying(t *testing.T) {
	brackets := dirrename.TitleFilter{Start: "【", End: "】"}
	fullTilde := dirrename.TitleFilter{Start: "～", End: "～"}
	halfTilde := dirrename.TitleFilter{Start: "~", End: "~"}
	books := dirrename.TitleFilter{Start: "《", End: "》"}

	for _, tc := range []struct {
		name    string
		title   string
		filters []dirrename.TitleFilter
		want    string
	}{
		{"collapse spaces", "Title 【特典】 Vol.2", []dirrename.TitleFilter{brackets}, "Title Vol.2"},
		{"multiple pairs", "a【one】b【two】c", []dirrename.TitleFilter{brackets}, "abc"},
		{"nearest non-nesting", "【a【b】Title", []dirrename.TitleFilter{brackets}, "Title"},
		{"unclosed literal", "Title【open", []dirrename.TitleFilter{brackets}, "Title【open"},
		{"overlapping multi-rune", "<<a<<b>>c>>", []dirrename.TitleFilter{{Start: "<<", End: ">>"}}, "c>>"},
		{"multi-rune", "{{pre}}Title{{post}}", []dirrename.TitleFilter{{Start: "{{", End: "}}"}}, "Title"},
		{"empty interior", "Title ~~ End", []dirrename.TitleFilter{halfTilde}, "Title End"},
		{"delimiter keeps spaces", "Title - bonus - Vol.2", []dirrename.TitleFilter{{Start: " - ", End: " - "}}, "TitleVol.2"},
		{"space-padded delimiter requires spaces", "Title-bonus- Vol.2", []dirrename.TitleFilter{{Start: " - ", End: " - "}}, "Title-bonus- Vol.2"},
		{"filename-illegal delimiters", "Title <tag> /note/ End", []dirrename.TitleFilter{{Start: "<", End: ">"}, {Start: "/", End: "/"}}, "Title End"},
		{"newlines collapse when changed", "Title\n【特典\n详细】\nVol.2", []dirrename.TitleFilter{brackets}, "Title Vol.2"},
		{"distinguish tildes and U+301C", "Title~a~～b～〜c〜", []dirrename.TitleFilter{fullTilde, halfTilde}, "Title〜c〜"},
		{"mixed tilde stays literal", "Title~mixed～", []dirrename.TitleFilter{fullTilde, halfTilde}, "Title~mixed～"},
		{"wave dash stays literal", "Title〜mixed～", []dirrename.TitleFilter{fullTilde, halfTilde}, "Title〜mixed～"},
		{"no match preserves fullwidth space", "作品名　副标题", []dirrename.TitleFilter{brackets}, "作品名　副标题"},
		{"match collapses fullwidth space", "【特典】　作品名　副标题", []dirrename.TitleFilter{brackets}, "作品名 副标题"},
		{"book brackets", "Title 《特典》 Vol.2", []dirrename.TitleFilter{books}, "Title Vol.2"},
		{"heart emoji selector to text", "Title ♥特典♥ End", []dirrename.TitleFilter{{Start: "♥️", End: "♥️"}}, "Title End"},
		{"heart text to emoji selector", "Title ♥️特典♥️ End", []dirrename.TitleFilter{{Start: "♥", End: "♥"}}, "Title End"},
		{"consecutive trailing VS", "Title ♥️特典♥️\uFE0E End", []dirrename.TitleFilter{{Start: "♥", End: "♥"}}, "Title End"},
		{"check selector variants", "Title ☑特典☑ End", []dirrename.TitleFilter{{Start: "☑️", End: "☑️"}}, "Title End"},
		{"check text filter on emoji", "Title ☑️特典☑️ End", []dirrename.TitleFilter{{Start: "☑", End: "☑"}}, "Title End"},
		{"preceding VS preserved", "⭐\uFE0F♥a♥", []dirrename.TitleFilter{{Start: "♥️", End: "♥️"}}, "⭐\uFE0F"},
		{"embedded VS in delimiter", "Title ♥️A♥️B End", []dirrename.TitleFilter{{Start: "♥", End: "♥B"}}, "Title End"},
		{"empty guard single", "【only】", []dirrename.TitleFilter{brackets}, "【only】"},
		{"empty guard atomic all-or-nothing", "【A】【B】", []dirrename.TitleFilter{brackets}, "【A】【B】"},
		{"empty guard with fullwidth space", "【only】　", []dirrename.TitleFilter{brackets}, "【only】　"},
		{"per-rule empty guard", "【CV.○○】  ～作品名～", []dirrename.TitleFilter{brackets, fullTilde}, "～作品名～"},
		{"empty guard skips collapse", "  【only】  ", []dirrename.TitleFilter{brackets}, "  【only】  "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := planSingleTitle(t, tc.title, tc.filters)
			if o.Action == "blocked" {
				t.Fatalf("unexpected block: %+v", o)
			}
			if o.RawName != "[RJ00000001] "+tc.want {
				t.Fatalf("got raw %q, want %q", o.RawName, "[RJ00000001] "+tc.want)
			}
		})
	}
}

func TestOriginalEmptyAndWhitespaceTitlesStillBlock(t *testing.T) {
	for _, title := range []string{"", "   ", "\u3000"} {
		o := planSingleTitle(t, title, []dirrename.TitleFilter{{Start: "【", End: "】"}})
		if o.ReasonCode != "METADATA_MISSING" {
			t.Fatalf("title %q got %+v, want METADATA_MISSING", title, o)
		}
	}
}

func TestTitleFilterValidationAndDeduplication(t *testing.T) {
	_, task, m := fixture(t, "title")
	members := []*workset.WorksetMember{m}

	many := func(n int, dup bool) string {
		items := make([]dirrename.TitleFilter, 0, n)
		for i := range n {
			if dup && i > 0 {
				items = append(items, dirrename.TitleFilter{Start: "[0", End: "0]"})
				continue
			}
			items = append(items, dirrename.TitleFilter{
				Start: "[" + string(rune('a'+i%26)) + string(rune('0'+i/26)),
				End:   "]",
			})
		}
		b, _ := json.Marshal(dirrename.Common{Template: "[{rj}] {title}", TitleFilters: items})
		return string(b)
	}

	for _, bad := range []string{
		`{"template":"[{rj}] {title}","title_filters":null}`,
		`{"template":"[{rj}] {title}","title_filters":[{"start":"","end":"】"}]}`,
		`{"template":"[{rj}] {title}","title_filters":[{"start":"【","end":""}]}`,
		`{"template":"[{rj}] {title}","title_filters":[{"start":"   ","end":"】"}]}`,
		`{"template":"[{rj}] {title}","title_filters":[{"start":"\u3000","end":"】"}]}`,
		`{"template":"[{rj}] {title}","title_filters":[{"start":"\uFE0F","end":"】"}]}`,
		`{"template":"[{rj}] {title}","title_filters":[{"start":" \uFE0F ","end":"】"}]}`,
		`{"template":"[{rj}] {title}","title_filters":[{"start":"a\nb","end":"】"}]}`,
		`{"template":"[{rj}] {title}","title_filters":[{"start":"a\x00","end":"】"}]}`,
		`{"template":"[{rj}] {title}","title_filters":[{"start":"【","end":"】","extra":1}]}`,
		`{"template":"[{rj}] {title}","title_filters":[{"start":"` + strings.Repeat("💖", 17) + `","end":"】"}]}`,
		many(33, false),
		many(33, true),
		`{"template":"[{rj}] {title}","strip_bracketed_title":true,"title_filters":` + func() string {
			b, _ := json.Marshal(slices.Repeat([]dirrename.TitleFilter{{Start: "【", End: "】"}}, 32))
			return string(b)
		}() + `}`,
	} {
		draft := `{"schema_version":1,"common":` + bad + `,"members":[]}`
		if err := task.ValidateDraft([]byte(draft), members); err == nil {
			t.Errorf("ValidateDraft accepted %s", bad)
		}
		seed, _, _ := task.SeedDraft(nil)
		if _, _, err := task.ApplyCommonSettings(seed, json.RawMessage(bad)); err == nil {
			t.Errorf("ApplyCommonSettings accepted %s", bad)
		}
	}

	// 16 emoji runes, space-padded literal, filename-illegal chars, 32 rules, VS dedup.
	max16 := strings.Repeat("💖", 16)
	valid := []byte(
		`{"template":"[{rj}] {title}","title_filters":[{"start":"` + max16 + `","end":" - "},{"start":"♥️","end":"♥️"},{"start":"♥","end":"♥"}]}`,
	)
	seed, _, _ := task.SeedDraft(nil)
	updated, _, err := task.ApplyCommonSettings(seed, valid)
	if err != nil {
		t.Fatalf("ApplyCommonSettings rejected valid filters: %v", err)
	}
	var got dirrename.Draft
	if err = json.Unmarshal(updated, &got); err != nil {
		t.Fatal(err)
	}
	want := []dirrename.TitleFilter{
		{Start: max16, End: " - "},
		{Start: "♥️", End: "♥️"},
	}
	if !slices.Equal(got.Common.TitleFilters, want) {
		t.Fatalf("deduplicated filters = %+v, want %+v", got.Common.TitleFilters, want)
	}
	if _, _, err = task.ApplyCommonSettings(seed, json.RawMessage(many(32, false))); err != nil {
		t.Fatalf("32 filters rejected: %v", err)
	}
}

func TestDisabledFiltersKeepOldDraftHashAndCommonSaveClearsAll(t *testing.T) {
	_, task, m := fixture(t, "title")
	old, oldHash, _ := task.SeedDraft(nil)

	for _, raw := range [][]byte{
		[]byte(`{"schema_version":1,"common":{"template":"[{rj}] {title}","strip_bracketed_title":false,"strip_tilde_title":false,"strip_book_title":false},"members":[]}`),
		[]byte(`{"schema_version":1,"common":{"template":"[{rj}] {title}","title_filters":[]},"members":[]}`),
	} {
		normalized, hash, version, err := task.NormalizeDraft(raw, []*workset.WorksetMember{m})
		if err != nil || string(normalized) != string(old) || hash != oldHash || version != 1 {
			t.Fatalf("off-state draft mismatch for %s: %s hash=%s err=%v", raw, normalized, hash, err)
		}
	}

	withLegacy := []byte(
		`{"schema_version":1,"common":{"template":"[{rj}] {title}","strip_bracketed_title":true,"strip_tilde_title":true,"strip_book_title":true},"members":[]}`,
	)
	updated, _, err := task.ApplyCommonSettings(withLegacy, json.RawMessage(`{"template":"[{rj}] {title}"}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(updated) != string(old) {
		t.Fatalf("omitted filters stayed enabled: %s", updated)
	}
}
