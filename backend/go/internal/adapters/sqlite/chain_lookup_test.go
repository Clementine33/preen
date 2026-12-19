package sqlite_test

import (
	"slices"
	"testing"

	"github.com/Clementine33/preen/backend/internal/works"
)

func TestChainLookupStandaloneEditions(t *testing.T) {
	for _, pair := range []struct{ root, page, first, second string }{
		{string(rootA), string(pageX), "JPN", "CHI_HANS"},
		{"RJ01181357", "RJ01257790", "CHI_HANS", "JPN"},
	} {
		root, page := pair.root, pair.page
		const sibling = "RJ01600000"
		for _, tc := range []struct {
			name string
			rows []chainRow
			want []string
		}{
			{"root only", []chainRow{{id: root, copyIn: 1}}, []string{root}},
			{"page only", []chainRow{{id: page, copyIn: 2}}, []string{page}},
			{"siblings", []chainRow{
				{id: root, copyIn: 1}, {id: page, copyIn: 2},
				{id: sibling, copyIn: 1, role: "parent", original: root, language: "CHI_HANT"},
				{id: "RJ01600001", copyIn: 1, role: "child", original: root, language: "JPN"},
				{id: "RJ01600002", copyIn: 1, role: "parent", original: root, language: "JPN"},
			}, []string{root, page, sibling}},
		} {
			t.Run(root+"/"+tc.name, func(t *testing.T) {
				repo := newTestRepository(t)
				libs := chainScene(t, repo, tc.rows)
				catalog := works.NewService(repo, nil, nil, nil, "")
				for _, row := range tc.rows {
					if row.id == root || row.id == page {
						req := standaloneGroups()
						req.Editions.Items = []works.ImportEditionItem{
							{VersionRootRJ: root, Language: pair.first, DisplayOrder: 1},
							{VersionRootRJ: page, Language: pair.second, DisplayOrder: 2},
						}
						if _, refusal := catalog.Import(code(t, row.id), req); refusal != nil {
							t.Fatal(refusal)
						}
					}
				}
				for _, q := range []string{root, page} {
					if got := listedIDs(t, repo, works.Filter{Query: &q}); !slices.Equal(got, tc.want) {
						t.Fatalf("q=%s: got %v, want %v", q, got, tc.want)
					}
				}
				if tc.name == "siblings" {
					filter := works.Filter{
						Query:     &page,
						Libraries: libs[:1],
						Direction: works.Descending,
						Limit:     1,
						Page:      2,
					}
					got, err := repo.ListWorks(filter)
					if err != nil || got.Total != 2 || len(got.Works) != 1 || string(got.Works[0].ID) != root {
						t.Fatalf("second page in root library: %+v, %v", got, err)
					}
				}
			})
		}
	}
}

func TestChainLookupResolvesExternalReportAfterDeletion(t *testing.T) {
	repo := newTestRepository(t)
	const root, page = "RJ00305407", "RJ00403014"
	chainScene(t, repo, []chainRow{{id: root, copyIn: 1}, {id: page}})
	catalog := works.NewService(repo, nil, nil, nil, "")
	req := standaloneGroups()
	req.Editions.Items[0].VersionRootRJ, req.Editions.Items[1].VersionRootRJ = page, root
	if _, refusal := catalog.Import(page, req); refusal != nil {
		t.Fatal(refusal)
	}
	filter := works.Filter{Query: new("RJ403014")}
	if got := listedIDs(t, repo, filter); !slices.Equal(got, []string{root, page}) {
		t.Fatalf("copyless exact hit: %v", got)
	}
	if refusal := catalog.Delete(page); refusal != nil {
		t.Fatal(refusal)
	}
	if _, err := repo.DB().Exec(`INSERT INTO circles (id, source, name) VALUES ('c', 'dlsite', 'circle');
		UPDATE works SET circle_id = 'c'`); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{page, "RJ403014"} {
		if got := listedIDs(t, repo, works.Filter{Query: &q}); !slices.Equal(got, []string{root}) {
			t.Fatalf("external q=%s: %v", q, got)
		}
	}
	facets, err := repo.ListFacets(works.FacetCircle, filter)
	if err != nil || len(facets) != 1 || facets[0].WorkCount != 1 {
		t.Fatalf("facets: %+v, %v", facets, err)
	}
	pick, found, err := repo.RandomWork(filter, "")
	if err != nil || !found || pick.ID != root || pick.Index != 0 {
		t.Fatalf("random: %+v, %v, %v", pick, found, err)
	}
	// A new incoming original reference vetoes the surviving static proposal.
	saveCleanupReport(t, repo, "RJ00403030", works.ImportRelations{Role: "parent", OriginalRJ: new(page)})
	if got := listedIDs(t, repo, filter); len(got) != 0 {
		t.Fatalf("rejected proposal still expanded: %v", got)
	}
}
