package sqlite_test

import (
	"slices"
	"testing"

	"github.com/Clementine33/preen/backend/internal/works"
)

func TestMultiEditionHeldSlots(t *testing.T) {
	const root, page, sibling, child = string(rootA), string(pageX), "RJ01018470", "RJ01018471"
	for _, tc := range []struct {
		name    string
		rows    []chainRow
		reports []string
		want    []string
	}{
		{"root only", []chainRow{{id: root, copyIn: 1}}, []string{root}, nil},
		{"page only", []chainRow{{id: page, copyIn: 1}}, []string{page}, nil},
		{"both", []chainRow{{id: root, copyIn: 1}, {id: page, copyIn: 2}}, []string{root, page}, []string{root, page}},
		{"root without report", []chainRow{{id: root, copyIn: 1}, {id: page, copyIn: 2}}, []string{page}, []string{root, page}},
		{"only mentioned", []chainRow{{id: root, copyIn: 1}, {id: page, copyIn: 2}}, []string{root}, nil},
		{"same slot", []chainRow{{id: page, copyIn: 1}, {id: child, copyIn: 2, role: "child", parent: page}}, []string{page}, nil},
		{"external root", []chainRow{
			{id: page, copyIn: 1}, {id: sibling, copyIn: 2}, {id: child, copyIn: 2, role: "child", parent: page},
		}, []string{page, sibling}, []string{page, sibling, child}},
		{"legacy chain", []chainRow{
			{id: root, role: "original", copyIn: 1}, {id: page, copyIn: 1, role: "parent", original: root, language: "CHI_HANS"},
			{id: sibling, copyIn: 1, role: "parent", original: root, language: "NM"}, {id: child, copyIn: 1, role: "child", original: root},
		}, nil, []string{root, page}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newTestRepository(t)
			chainScene(t, repo, tc.rows)
			cat := works.NewService(repo, nil, nil, nil, "")
			for _, id := range tc.reports {
				group := standaloneGroups()
				group.Editions.Items = append(
					group.Editions.Items,
					works.ImportEditionItem{VersionRootRJ: sibling, Language: "CHI_HANT", DisplayOrder: 3},
				)
				if _, err := cat.Import(code(t, id), group); err != nil {
					t.Fatal(err)
				}
			}
			if got := listedIDs(t, repo, works.Filter{MultiEdition: new(true)}); !slices.Equal(got, tc.want) {
				t.Fatalf("multi: got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMultiEditionReportedOriginalSlot(t *testing.T) {
	const root, translation = "RJ01154500", "RJ01638952"
	chinese := works.EditionDeclaration{VersionRootRJ: root, Language: "CHI_HANT", DisplayOrder: 1}
	japanese := works.EditionDeclaration{VersionRootRJ: "RJ01638951", Language: "JPN", DisplayOrder: 1}
	page := works.EditionDeclaration{VersionRootRJ: "RJ01638953", Language: "CHI_HANS", DisplayOrder: 2}
	for _, tc := range []struct {
		name  string
		rows  []works.EditionDeclaration
		multi bool
	}{
		{"tied first", []works.EditionDeclaration{chinese, japanese}, false},
		{"missing order", []works.EditionDeclaration{{VersionRootRJ: root, Language: "CHI_HANT"}, page}, false},
		{"missing self", []works.EditionDeclaration{japanese}, false},
		{"rejected proposal", []works.EditionDeclaration{
			japanese, {VersionRootRJ: root, Language: "CHI_HANT", DisplayOrder: 2},
		}, false},
		{"indistinguishable products", []works.EditionDeclaration{
			{VersionRootRJ: root, Language: "JPN,CHI_HANT", DisplayOrder: 1},
			{VersionRootRJ: japanese.VersionRootRJ, Language: "JPN,CHI_HANT", DisplayOrder: 2},
		}, false},
		{"only a separate Chinese page survives", []works.EditionDeclaration{
			{VersionRootRJ: root, Language: "JPN,CHI_HANT", DisplayOrder: 1},
			page, {VersionRootRJ: japanese.VersionRootRJ, Language: "JPN,CHI_HANT", DisplayOrder: 3},
		}, false},
		{"empty list", nil, true},
		{"separate Chinese page", []works.EditionDeclaration{page}, true},
		{"legacy Japanese self", []works.EditionDeclaration{{VersionRootRJ: root, Language: "JPN"}, page}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newTestRepository(t)
			chainScene(t, repo, []chainRow{
				{id: root, copyIn: 1},
				{id: translation, copyIn: 2, role: "child", original: root, language: "CHI_HANS"},
			})
			items, err := works.EditionCandidates(tc.rows)
			if err != nil {
				t.Fatal(err)
			}
			group := standaloneGroups()
			group.Editions.Declarations, group.Editions.Items = tc.rows, items
			cat := works.NewService(repo, nil, nil, nil, "")
			if _, err := cat.Import(root, group); err != nil {
				t.Fatal(err)
			}
			detail, refusal := cat.Detail(root)
			if refusal != nil {
				t.Fatal(refusal)
			}
			if !tc.multi && (detail.Relation.EditionLanguage != nil || len(detail.EditionTree) != 0) {
				t.Errorf("inferred a slot for an unresolved original: %+v", detail)
			}
			child, refusal := cat.Detail(translation)
			if refusal != nil || (len(child.EditionTree) != 0) != tc.multi {
				t.Errorf("original in translation tree: %+v, %v", child, refusal)
			}
			got := listedIDs(t, repo, works.Filter{MultiEdition: &tc.multi})
			if !slices.Equal(got, []string{root, translation}) {
				t.Errorf("multi=%t: got %v, want original and translation", tc.multi, got)
			}
			if got := listedIDs(t, repo, works.Filter{MultiEdition: new(!tc.multi)}); len(got) != 0 {
				t.Errorf("multi=%t: got %v, want none", !tc.multi, got)
			}
		})
	}
}

func TestMultiEditionLegacyOriginalSlot(t *testing.T) {
	for _, tc := range []struct {
		name     string
		id       works.WorkCode
		language string
		order    int
		multi    bool
	}{
		{"Chinese self", rootA, "CHI_HANS", 1, false},
		{"Japanese other", "RJ01018470", "JPN", 1, false},
		{"ordered Japanese self", rootA, "JPN", 2, false},
		{"unordered Japanese self", rootA, "JPN", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newTestRepository(t)
			chainScene(t, repo, []chainRow{
				{id: string(rootA), role: "original", copyIn: 1},
				{id: string(pageX), role: "child", original: string(rootA), language: "CHI_HANS", copyIn: 1},
			})
			// Released catalogs retained entries without any static evidence row.
			if _, err := repo.DB().Exec(`INSERT INTO work_language_editions
				(work_id, version_root_rj, language, display_order) VALUES (?, ?, ?, ?)`, rootA, tc.id, tc.language, tc.order); err != nil {
				t.Fatal(err)
			}
			child, refusal := works.NewService(repo, nil, nil, nil, "").Detail(pageX)
			if refusal != nil || (len(child.EditionTree) != 0) != tc.multi {
				t.Errorf("original in translation tree: %+v, %v", child, refusal)
			}
			if got := listedIDs(t, repo, works.Filter{MultiEdition: &tc.multi}); len(got) != 2 {
				t.Errorf("multi=%t: got %v, want original and translation", tc.multi, got)
			}
		})
	}
}

func TestMultiEditionChineseOriginal(t *testing.T) {
	const root, page, other, copyless, unknown = "RJ01154500", "RJ01638951", "RJ01638952", "RJ01638953", "RJ01638954"
	repo := newTestRepository(t)
	libs := chainScene(t, repo, []chainRow{
		{id: root, copyIn: 1}, {id: page, copyIn: 2},
		{id: other, copyIn: 1, role: "parent", language: "JPN", original: root},
		{id: copyless, role: "child", language: "CHI_HANS", original: root},
		{id: unknown, copyIn: 1},
	})
	if _, err := repo.DB().Exec(`INSERT INTO circles (id, source, name) VALUES ('c', 'dlsite', 'circle');
		UPDATE works SET circle_id = 'c';
		UPDATE libraries SET last_scan_status='error' WHERE id=?`, libs[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB().Exec(`INSERT INTO work_copies (id, work_id, library_id, rel_path, created_at)
			SELECT 'duplicate', work_id, library_id, 'another', created_at FROM work_copies WHERE work_id=?`, page); err != nil {
		t.Fatal(err)
	}
	group := standaloneGroups()
	group.Editions.Declarations = []works.EditionDeclaration{
		{VersionRootRJ: root, Language: "JPN,CHI_HANT", Label: new("繁体中文"), DisplayOrder: 1},
		{VersionRootRJ: page, Language: "JPN,CHI_HANT", Label: new("日本語"), DisplayOrder: 2},
	}
	items, err := works.EditionCandidates(group.Editions.Declarations)
	if err != nil {
		t.Fatal(err)
	}
	group.Editions.Items = items
	cat := works.NewService(repo, nil, nil, nil, "")
	check := func(multi bool, libraries []string, want ...string) {
		t.Helper()
		f := works.Filter{MultiEdition: &multi, Libraries: libraries}
		if got := listedIDs(t, repo, f); !slices.Equal(got, want) {
			t.Fatalf("multi=%t: got %v, want %v", multi, got, want)
		}
		facets, err := repo.ListFacets(works.FacetCircle, f)
		if err != nil || len(facets) != 1 || facets[0].WorkCount != len(want) {
			t.Fatalf("facets %v, %v", facets, err)
		}
	}
	check(false, nil, root, page, other, copyless, unknown)
	for _, id := range []string{page, root} {
		if _, refusal := cat.Import(code(t, id), group); refusal != nil {
			t.Fatal(refusal)
		}
		check(true, nil, root, page)
		check(false, nil, other, copyless, unknown)
		check(true, libs[:1], root)
		check(false, libs[:1], other, unknown)
	}
}

// Synthetic declarations disagree about the unreported original's slot.
func TestMultiEditionConflictingRootSlots(t *testing.T) {
	const page = "RJ01018470"
	repo := newTestRepository(t)
	chainScene(t, repo, []chainRow{
		{id: string(rootA), copyIn: 1}, {id: string(pageX), copyIn: 1}, {id: page, copyIn: 1},
	})
	cat := works.NewService(repo, nil, nil, nil, "")
	if _, err := cat.Import(pageX, standaloneGroups()); err != nil {
		t.Fatal(err)
	}
	group := standaloneGroups()
	group.Editions.Items[0].VersionRootRJ = page
	group.Editions.Items[1].Language = "CHI_HANT"
	if _, err := cat.Import(page, group); err != nil {
		t.Fatal(err)
	}
	if got := listedIDs(t, repo, works.Filter{MultiEdition: new(true)}); len(got) != 0 {
		t.Fatalf("inferred disputed original: %v", got)
	}
}

func TestMultiEditionSingleProduct(t *testing.T) {
	repo := newTestRepository(t)
	cat := works.NewService(repo, nil, nil, nil, "")
	const subtitles, chinese, free = "RJ00305407", "RJ01000001", "RJ01000002"
	chainScene(t, repo, []chainRow{{id: subtitles, copyIn: 1}, {id: chinese, copyIn: 1}, {id: free, copyIn: 1}})
	for id, languages := range map[string]string{subtitles: "JPN,CHI_HANS,CHI_HANT", chinese: "CHI_HANS", free: "NM"} {
		group := standaloneGroups()
		group.Editions.Declarations = []works.EditionDeclaration{
			{VersionRootRJ: id, Language: languages, DisplayOrder: 1},
		}
		items, err := works.EditionCandidates(group.Editions.Declarations)
		if err != nil {
			t.Fatal(err)
		}
		group.Editions.Items = items
		if _, refusal := cat.Import(code(t, id), group); refusal != nil {
			t.Fatal(refusal)
		}
	}
	if got := listedIDs(t, repo, works.Filter{MultiEdition: new(true)}); len(got) != 0 {
		t.Fatalf("counted a single product twice: %v", got)
	}
}

func TestMultiEditionLanguageFreeOriginalHasNoJapaneseFallback(t *testing.T) {
	repo := newTestRepository(t)
	chainScene(t, repo, []chainRow{
		{id: string(rootA), role: "original", copyIn: 1},
		{id: string(pageX), role: "parent", original: string(rootA), language: "CHI_HANS", copyIn: 1},
	})
	cat := works.NewService(repo, nil, nil, nil, "")
	core := &works.ImportCore{Source: "dlsite", FetchedAt: testStamp, Language: new("NM")}
	if _, refusal := cat.Import(rootA, works.ImportRequest{Core: core}); refusal != nil {
		t.Fatal(refusal)
	}
	if got := listedIDs(t, repo, works.Filter{MultiEdition: new(true)}); len(got) != 0 {
		t.Fatalf("counted language-free original as Japanese: %v", got)
	}
}
