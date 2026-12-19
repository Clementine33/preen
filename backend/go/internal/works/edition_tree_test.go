package works_test

import (
	"slices"
	"testing"

	"github.com/Clementine33/preen/backend/internal/works"
)

var (
	chain = []works.LanguageEdition{
		{VersionRootRJ: "RJ01289610", Language: "CHI_HANS", Label: new("简中")},
		{VersionRootRJ: "RJ01291590", Language: "CHI_HANT", Label: new("繁中")},
		{VersionRootRJ: "RJ01299999", Language: "ENG"},
	}
	chainChildren = map[works.WorkCode][]works.WorkCode{
		"RJ01289610": {"RJ01289700", "RJ01289611"},
	}
	chainPresence = map[works.WorkCode]works.Presence{
		"RJ01287230": {IsWork: true, Held: true},
		"RJ01289610": {IsWork: true},
		"RJ01289611": {IsWork: true, Held: true},
		"RJ01289700": {IsWork: true},
	}
)

func rjs(slots []works.EditionSlot) []string {
	var out []string
	for _, s := range slots {
		out = append(out, s.Language+":"+string(s.Root.RJ))
		for _, n := range s.Translations {
			out = append(out, string(n.RJ))
		}
	}
	return out
}

func TestEditionTreeFromTheOriginalsPage(t *testing.T) {
	got := works.BuildEditionTree("RJ01287230", chain, works.ResolvedRelation{Role: new(works.RoleOriginal)},
		chainChildren, chainPresence)
	want := []string{"JPN:RJ01287230", "CHI_HANS:RJ01289610", "RJ01289611", "RJ01289700", "CHI_HANT:RJ01291590"}
	if !slices.Equal(rjs(got), want) {
		t.Fatalf("tree = %v, want %v (other languages dropped, translations ordered by RJ)", rjs(got), want)
	}
	if !got[0].Held || !got[1].Held || got[2].Held {
		t.Errorf("held = %v %v %v, want JPN and the held-translation slot only", got[0].Held, got[1].Held, got[2].Held)
	}
	if got[1].Root.IsWork != true || got[1].Root.Held || got[2].Root.IsWork {
		t.Errorf("edition page flags wrong: %+v / %+v", got[1].Root, got[2].Root)
	}
}

func TestEditionTreeFromAnEditionPageAndATranslation(t *testing.T) {
	zh := "CHI_HANS"
	orig := works.WorkCode("RJ01287230")
	page := works.BuildEditionTree(
		"RJ01289610",
		chain,
		works.ResolvedRelation{
			Role:       new(works.RoleParent),
			Language:   &zh,
			OriginalID: &orig,
		},
		chainChildren,
		chainPresence,
	)
	if got := rjs(page); got[0] != "JPN:RJ01287230" || got[1] != "CHI_HANS:RJ01289610" {
		t.Errorf("page tree = %v", got)
	}

	parent := works.WorkCode("RJ01289610")
	child := works.BuildEditionTree("RJ01289611", chain,
		works.ResolvedRelation{Role: new(works.RoleChild), Language: &zh, OriginalID: &orig, ParentID: &parent},
		chainChildren, chainPresence)
	if child[1].Translations[0].RJ != "RJ01289611" || child[1].Translations[0].Role != works.TreeRoleTranslation {
		t.Errorf("translation not listed under its page: %+v", child[1])
	}
}

// A held 繁中 translation shows under a page nobody fetched: the page is known
// only through the translation's parent, and the work list has no entry.
func TestEditionTreeKnowsAPageOnlyThroughItsTranslation(t *testing.T) {
	zh := "CHI_HANT"
	orig, parent := works.WorkCode("RJ01287230"), works.WorkCode("RJ01291590")
	got := works.BuildEditionTree("RJ01291591", nil,
		works.ResolvedRelation{Role: new(works.RoleChild), Language: &zh, OriginalID: &orig, ParentID: &parent},
		nil, map[works.WorkCode]works.Presence{"RJ01291591": {IsWork: true, Held: true}})
	want := []string{"JPN:RJ01287230", "CHI_HANT:RJ01291590", "RJ01291591"}
	if !slices.Equal(rjs(got), want) {
		t.Fatalf("tree = %v, want %v", rjs(got), want)
	}
	if got[1].Root.IsWork || !got[1].Held {
		t.Errorf("page = %+v held=%v, want a non-work page held through its translation", got[1].Root, got[1].Held)
	}
}

func TestEditionTreeIsNilWithoutAnyOtherNode(t *testing.T) {
	nm := works.BuildEditionTree("RJ00000001", nil, works.ResolvedRelation{Role: new(works.RoleOriginal)}, nil, nil)
	onlyOther := works.BuildEditionTree(
		"RJ00000001",
		[]works.LanguageEdition{{VersionRootRJ: "RJ00000009", Language: "ENG"}},
		works.ResolvedRelation{Role: new(works.RoleOriginal)},
		nil,
		nil,
	)
	onlyChineseSelf := works.BuildEditionTree(
		"RJ00000001",
		[]works.LanguageEdition{{VersionRootRJ: "RJ00000001", Language: "CHI_HANS"}},
		works.ResolvedRelation{Role: new(works.RoleOriginal)},
		nil,
		nil,
	)
	if nm != nil || onlyOther != nil || onlyChineseSelf != nil {
		t.Errorf("tree = %v / %v / %v, want nil", nm, onlyOther, onlyChineseSelf)
	}
}

func TestEditionTreeKeepsUnorderedLegacyJapaneseOriginal(t *testing.T) {
	editions := []works.LanguageEdition{
		{VersionRootRJ: "RJ01287230", Language: "JPN"},
		{VersionRootRJ: "RJ01289610", Language: "CHI_HANS"},
	}
	got := works.BuildEditionTree(
		"RJ01287230",
		editions,
		works.ResolvedRelation{Role: new(works.RoleOriginal)},
		nil,
		nil,
	)
	if !slices.Equal(rjs(got), []string{"JPN:RJ01287230", "CHI_HANS:RJ01289610"}) {
		t.Fatalf("tree = %v", rjs(got))
	}
}

func TestOriginalEditionLanguageIsNotInheritedByTranslations(t *testing.T) {
	const root, child works.WorkCode = "RJ01154500", "RJ01638951"
	resolved := works.Resolve(works.Evidence{
		Self: map[works.WorkCode]works.RelationSelf{
			root: {Role: works.RoleOriginal, Source: works.SourceDLsite},
		},
		DeclaredChildren: map[works.WorkCode][]works.WorkCode{root: {child}},
		Editions: map[works.WorkCode]works.EditionEvidence{root: {
			Source: works.SourceDLsite, Language: "CHI_HANT", FirstRJ: root, FirstLanguage: "CHI_HANT",
		}},
	}).Relations
	if resolved[root].EditionLanguage == nil || *resolved[root].EditionLanguage != "CHI_HANT" ||
		resolved[child].Language != nil || resolved[child].EditionLanguage != nil {
		t.Fatalf("relations = %+v", resolved)
	}
}

func TestSplitEditionLabels(t *testing.T) {
	const id works.WorkCode = "RJ00305407"
	ja := works.EditionDeclaration{VersionRootRJ: "RJ305407", Language: "JPN", Label: new("日本語"), DisplayOrder: 1}
	zh := works.EditionDeclaration{VersionRootRJ: string(id), Language: "CHI_HANS", Label: new("簡体中文"), DisplayOrder: 1}
	for _, rows := range [][]works.EditionDeclaration{{ja, zh}, {zh, ja}} {
		rows = append(rows, works.EditionDeclaration{VersionRootRJ: "RJ403014", Language: "CHI_HANS", DisplayOrder: 2})
		items, err := works.EditionCandidates(rows)
		if err != nil || len(items) != 2 || items[0].Language != "JPN" || items[0].Label == nil ||
			*items[0].Label != "日本語" {
			t.Fatalf("candidates = %+v, %v", items, err)
		}
		valid, refusal := works.ValidateImport(id, works.ImportRequest{Editions: &works.ImportEditions{
			Source: "dlsite", FetchedAt: "2026-01-01T00:00:00.000000000Z", Items: items, Declarations: rows,
		}})
		if refusal != nil {
			t.Fatal(refusal)
		}
		fact := valid.Editions.Evidence
		if fact.FirstRJ != id || fact.Language != "JPN" || fact.Problem != "" {
			t.Fatalf("evidence = %+v", fact)
		}
	}
}

func TestContradictorySplitEditionLabels(t *testing.T) {
	const id works.WorkCode = "RJ00305407"
	for _, codes := range []string{"CHI_HANS", "JPN, CHI_HANS"} {
		rows := []works.EditionDeclaration{
			{VersionRootRJ: "RJ305407", Language: "JPN, CHI_HANS", Label: new("日本語"), DisplayOrder: 1},
			{VersionRootRJ: string(id), Language: codes, Label: new("繁体中文"), DisplayOrder: 1},
		}
		if codes != "CHI_HANS" {
			rows[1].Label = new("简体中文")
		}
		items, err := works.EditionCandidates(rows)
		if err != nil {
			t.Fatal(err)
		}
		valid, refusal := works.ValidateImport(id, works.ImportRequest{Editions: &works.ImportEditions{
			Source: "dlsite", FetchedAt: "2026-01-01T00:00:00.000000000Z", Items: items, Declarations: rows,
		}})
		if refusal != nil {
			t.Fatal(refusal)
		}
		if fact := valid.Editions.Evidence; fact.Problem == "" || fact.FirstRJ != "" || !fact.UnknownSlot {
			t.Fatalf("evidence = %+v", fact)
		}
	}
}

func TestBackupEditionsCannotInferAnotherOriginalOrUseConflictingLabels(t *testing.T) {
	const root, other works.WorkCode = "RJ01018238", "RJ01018467"
	for _, tc := range []struct {
		target works.WorkCode
		label  string
	}{
		{other, "日本語"},
		{root, "简体中文"},
	} {
		valid, refusal := works.ValidateImport(tc.target, works.ImportRequest{Editions: &works.ImportEditions{
			Source: "asmr_one", FetchedAt: "2026-01-01T00:00:00.000000000Z",
			Items: []works.ImportEditionItem{
				{VersionRootRJ: string(root), Language: "JPN", Label: &tc.label, DisplayOrder: 1},
				{VersionRootRJ: string(other), Language: "CHI_HANS", DisplayOrder: 2},
			},
		}})
		if refusal != nil {
			t.Fatal(refusal)
		}
		if fact := valid.Editions.Evidence; fact.FirstRJ != "" || fact.Language != "" {
			t.Fatalf("backup supplied an unsupported slot for %s: %+v", tc.target, fact)
		}
	}
}

func TestEditionTreeKeepsTheWorkItselfOutsideAPage(t *testing.T) {
	const original, self, sibling works.WorkCode = "RJ01018238", "RJ01018467", "RJ01018470"
	held := map[works.WorkCode]works.Presence{self: {IsWork: true, Held: true}}
	direct := works.BuildEditionTree(self, nil, works.ResolvedRelation{
		Role: new(works.RoleChild), Language: new("CHI_HANS"), OriginalID: new(original), ParentID: new(original),
	}, map[works.WorkCode][]works.WorkCode{original: {self, sibling}}, held)
	if !slices.Equal(rjs(direct), []string{"JPN:RJ01018238", "RJ01018467"}) || direct[0].Held {
		t.Errorf("direct translation: %+v", direct)
	}
	unreported := works.BuildEditionTree(self, []works.LanguageEdition{
		{VersionRootRJ: original, Language: "JPN", DisplayOrder: 1},
		{VersionRootRJ: self, Language: "CHI_HANS", DisplayOrder: 2},
		{VersionRootRJ: sibling, Language: "CHI_HANT", DisplayOrder: 3},
	}, works.ResolvedRelation{}, nil, held)
	if !slices.Equal(rjs(unreported), []string{"CHI_HANS:RJ01018467", "CHI_HANT:RJ01018470"}) {
		t.Errorf("work without a report: %v", rjs(unreported))
	}
}
