package sqlite_test

import (
	"testing"

	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/works"
)

func TestReverseEditionKeepsExternalOriginalAfterRescan(t *testing.T) {
	repo := newTestRepository(t)
	page := seedWork(t, repo, "RJ01638951")
	cat := works.NewService(repo, nil, nil, nil, "")
	group := standaloneGroups()
	group.Editions.Items = []works.ImportEditionItem{
		{VersionRootRJ: string(page), Language: "JPN", DisplayOrder: 2},
		{VersionRootRJ: "RJ01154500", Language: "CHI_HANT", DisplayOrder: 1},
	}
	if _, refusal := cat.Import(page, group); refusal != nil {
		t.Fatal(refusal)
	}
	if err := repo.SetEditionPagesListed(t.Context(), []works.WorkCode{"RJ01154500"}, nil); err != nil {
		t.Fatal(err)
	}
	check := func(wantItems int) {
		t.Helper()
		detail, refusal := cat.Detail(page)
		if refusal != nil || len(detail.Editions) != wantItems || treeRoots(detail) != "[RJ01638951 RJ01154500]" ||
			detail.EditionTree[1].Root.Role != "original" || detail.EditionTree[1].Root.IsWork ||
			detail.EditionTree[1].Language != "CHI_HANT" {
			t.Fatalf("external root = %+v, %v", detail, refusal)
		}
	}
	check(2)
	deleteAndRescan(t, repo, page)
	check(0)
}

func TestTranslationKeepsChineseOriginalAfterRescan(t *testing.T) {
	repo := newTestRepository(t)
	root := seedWork(t, repo, "RJ01154500")
	translation := seedWork(t, repo, "RJ01638952")
	cat := works.NewService(repo, nil, nil, nil, "")
	group := standaloneGroups()
	group.Editions.Items = []works.ImportEditionItem{
		{VersionRootRJ: string(root), Language: "CHI_HANT", DisplayOrder: 1},
		{VersionRootRJ: "RJ01638951", Language: "JPN", DisplayOrder: 2},
	}
	if _, refusal := cat.Import(root, group); refusal != nil {
		t.Fatal(refusal)
	}
	group.Relations.Role, group.Relations.Language = "child", new("CHI_HANS")
	group.Relations.OriginalRJ = new(string(root))
	if _, refusal := cat.Import(translation, group); refusal != nil {
		t.Fatal(refusal)
	}
	deleteAndRescan(t, repo, translation)
	detail, refusal := cat.Detail(translation)
	if refusal != nil || len(detail.Editions) != 0 || treeRoots(detail) != "[RJ01154500]" ||
		detail.EditionTree[0].Language != "CHI_HANT" || detail.EditionTree[0].Root.Role != works.TreeRoleOriginal {
		t.Fatalf("translation after rescan = %+v, %v", detail, refusal)
	}
}

func deleteAndRescan(t *testing.T, repo *sqlite.Repository, id works.WorkCode) {
	t.Helper()
	if err := repo.DeleteWork(id); err != nil {
		t.Fatal(err)
	}
	lib, err := repo.CreateLibrary("music", "/music")
	if err != nil {
		t.Fatal(err)
	}
	stageDir(t, repo, "scan", "/music", string(id))
	if _, err = repo.MergeStaging("scan", lib.ID, "/music"); err != nil {
		t.Fatal(err)
	}
}

func TestAmbiguousReverseEditionRetainsSelfReport(t *testing.T) {
	const multi = "JPN,CHI_HANT"
	for _, tc := range []struct {
		name, zh, ja, label string
		first               int
		conflict            bool
	}{
		{"no labels", multi, multi, "", 1, false},
		{"contradiction", "CHI_HANT", "JPN", "日本語", 1, true},
		{"missing self", "JPN", "", "", 1, false},
		{"tie", "CHI_HANT", "JPN", "", 1, true},
		{"missing order", "CHI_HANT", "JPN", "", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newTestRepository(t)
			page := seedWork(t, repo, "RJ01154500")
			cat := works.NewService(repo, nil, nil, nil, "")
			g := standaloneGroups()
			g.Editions.Declarations = []works.EditionDeclaration{
				{VersionRootRJ: "RJ01638951", Language: tc.zh, Label: &tc.label, DisplayOrder: tc.first},
			}
			if tc.ja != "" {
				order := 2
				if tc.name == "tie" {
					order = 1
				}
				g.Editions.Declarations = append(g.Editions.Declarations, works.EditionDeclaration{
					VersionRootRJ: string(page), Language: tc.ja, DisplayOrder: order,
				})
			}
			items, err := works.EditionCandidates(g.Editions.Declarations)
			if err != nil {
				t.Fatal(err)
			}
			g.Editions.Items = items
			out, refusal := cat.Import(page, g)
			if refusal != nil || (len(out.Warnings) > 0) != tc.conflict {
				t.Fatalf("import %+v %v", out, refusal)
			}
			detail, refusal := cat.Detail(page)
			if refusal != nil || *detail.Relation.Role != works.RoleOriginal || detail.Relation.OriginalID != nil ||
				detail.Relation.EditionLanguage != nil || len(detail.EditionTree) != 0 {
				t.Fatalf("inferred ambiguous original: %+v, %v", detail, refusal)
			}
		})
	}
}
