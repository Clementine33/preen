package sqlite_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/works"
)

const (
	hansPage = "RJ00000002"
	hantPage = "RJ00000003"
)

func importChineseEditions(t *testing.T, catalog *works.Service, at, hans, hant string) {
	t.Helper()
	if _, err := catalog.Import(deletionWork, works.ImportRequest{Editions: &works.ImportEditions{
		Source: "dlsite", FetchedAt: at,
		Items: []works.ImportEditionItem{
			{VersionRootRJ: hans, Language: "CHI_HANS", DisplayOrder: 1},
			{VersionRootRJ: hant, Language: "CHI_HANT", DisplayOrder: 2},
		},
	}}); err != nil {
		t.Fatal(err)
	}
}

func holdWork(t *testing.T, repo *sqlite.Repository, id string) {
	t.Helper()
	deletionSQL(
		t,
		repo,
		`INSERT INTO works(id,collected_at,updated_at) VALUES(?,?,?)`,
		id,
		deletionStamp,
		deletionStamp,
	)
	deletionSQL(t, repo, `INSERT INTO libraries(id,root_path) VALUES('held','/held')`)
	deletionSQL(t, repo, `INSERT INTO work_copies VALUES('held-copy',?,'held','work','now')`, id)
}

func treeRoots(detail *works.WorkDetail) string {
	roots := []works.WorkCode{}
	for _, slot := range detail.EditionTree {
		roots = append(roots, slot.Root.RJ)
	}
	return fmt.Sprint(roots)
}

func TestEditionTreeHidesUnlistedEditionPages(t *testing.T) {
	original := works.ImportRelations{Role: "original"}
	type reports map[works.WorkCode]works.ImportRelations
	for _, tc := range []struct {
		name            string
		reports         reports
		held            string
		checked, listed []works.WorkCode
		want            string
	}{
		{
			"unknown pages stay", reports{deletionWork: original}, "", nil, nil,
			"[RJ00000001 RJ00000002 RJ00000003]",
		},
		{
			"an unlisted page goes", reports{deletionWork: original}, "",
			[]works.WorkCode{hansPage, hantPage},
			[]works.WorkCode{hantPage},
			"[RJ00000001 RJ00000003]",
		},
		{
			"only the work itself remains", reports{deletionWork: original}, "",
			[]works.WorkCode{hansPage, hantPage}, nil,
			"[]",
		},
		{
			"a held page stays", reports{deletionWork: original}, hansPage,
			[]works.WorkCode{hansPage, hantPage}, nil,
			"[RJ00000001 RJ00000002]",
		},
		{
			"a page with a held translation stays",
			reports{deletionWork: original, "RJ00000004": {Role: "child", ParentRJ: new(hansPage)}},
			"RJ00000004",
			[]works.WorkCode{hansPage, hantPage}, nil,
			"[RJ00000001 RJ00000002]",
		},
		{
			"a translation nobody holds does not keep its page",
			reports{deletionWork: original, "RJ00000004": {Role: "child", ParentRJ: new(hansPage)}},
			"",
			[]works.WorkCode{hansPage}, nil,
			"[RJ00000001 RJ00000003]",
		},
		{
			"the work's own parent stays",
			reports{deletionWork: {
				Role: "child", Language: new("CHI_HANS"), ParentRJ: new(hansPage), OriginalRJ: new("RJ00000009"),
			}},
			"",
			[]works.WorkCode{hansPage, hantPage}, nil,
			"[RJ00000009 RJ00000002]",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := deletionRepository(t)
			catalog := works.NewService(repo, nil, nil, nil, "")
			importChineseEditions(t, catalog, deletionStamp, hansPage, hantPage)
			for id, report := range tc.reports {
				report.Source, report.FetchedAt = "dlsite", deletionStamp
				if _, err := catalog.ImportRelationReport(id, report); err != nil {
					t.Fatal(err)
				}
			}
			if tc.held != "" {
				holdWork(t, repo, tc.held)
			}
			assertListingOnlyFiltersTree(t, repo, tc.checked, tc.listed, tc.want)
		})
	}
}

func TestEditionTreeKeepsTheWorkAsItsOwnUnlistedPage(t *testing.T) {
	repo := deletionRepository(t)
	catalog := works.NewService(repo, nil, nil, nil, "")
	importChineseEditions(t, catalog, deletionStamp, string(deletionWork), hantPage)
	if _, err := catalog.ImportRelationReport(deletionWork, works.ImportRelations{
		Source:     "dlsite",
		FetchedAt:  deletionStamp,
		Role:       "parent",
		Language:   new("CHI_HANS"),
		OriginalRJ: new("RJ00000009"),
	}); err != nil {
		t.Fatal(err)
	}
	assertListingOnlyFiltersTree(
		t, repo, []works.WorkCode{deletionWork, hantPage}, nil, "[RJ00000009 RJ00000001]",
	)
}

// assertListingOnlyFiltersTree stores a check and compares the detail around it.
func assertListingOnlyFiltersTree(
	t *testing.T,
	repo *sqlite.Repository,
	checked, listed []works.WorkCode,
	want string,
) {
	t.Helper()
	before, _, err := repo.GetWork(deletionWork)
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.SetEditionPagesListed(t.Context(), checked, listed); err != nil {
		t.Fatal(err)
	}
	after, _, err := repo.GetWork(deletionWork)
	if err != nil {
		t.Fatal(err)
	}
	if got := treeRoots(after); got != want {
		t.Errorf("tree roots = %s, want %s", got, want)
	}
	if !reflect.DeepEqual(before.RelationNodes, after.RelationNodes) || len(after.RelationNodes) < 3 {
		t.Errorf("relation nodes changed: %+v, was %+v", after.RelationNodes, before.RelationNodes)
	}
	for i := range after.Editions {
		after.Editions[i].Listed = nil
	}
	if !reflect.DeepEqual(before.Editions, after.Editions) || len(after.Editions) != 2 {
		t.Errorf("language editions changed: %+v, was %+v", after.Editions, before.Editions)
	}
}

func TestEditionReimportKeepsKnownListing(t *testing.T) {
	repo := deletionRepository(t)
	catalog := works.NewService(repo, nil, nil, nil, "")
	importChineseEditions(t, catalog, deletionStamp, hansPage, hantPage)
	if err := repo.SetEditionPagesListed(t.Context(), []works.WorkCode{hansPage, hantPage}, nil); err != nil {
		t.Fatal(err)
	}
	importChineseEditions(t, catalog, "2026-09-28T10:00:00.000000000Z", hansPage, "RJ00000005")
	detail, _, err := repo.GetWork(deletionWork)
	if err != nil || len(detail.Editions) != 2 {
		t.Fatalf("detail: %+v, %v", detail, err)
	}
	if kept := detail.Editions[0].Listed; kept == nil || *kept {
		t.Errorf("known unlisted page = %v after a re-import", kept)
	}
	if fresh := detail.Editions[1].Listed; fresh != nil {
		t.Errorf("a page named for the first time = %v, want unknown", *fresh)
	}
}
