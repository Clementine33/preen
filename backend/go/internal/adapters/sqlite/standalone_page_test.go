package sqlite_test

import (
	"testing"

	"github.com/Clementine33/preen/backend/internal/works"
)

const (
	pageX  works.WorkCode = "RJ01018467"
	rootA  works.WorkCode = "RJ01018238"
	newer                 = "2026-09-28T10:00:00.000000000Z"
	newest                = "2026-09-29T10:00:00.000000000Z"
)

func standaloneGroups() works.ImportRequest {
	return works.ImportRequest{
		Relations: &works.ImportRelations{Source: "dlsite", FetchedAt: testStamp, Role: "original"},
		Editions: &works.ImportEditions{Source: "dlsite", FetchedAt: testStamp, Items: []works.ImportEditionItem{
			{VersionRootRJ: string(pageX), Language: "CHI_HANS", DisplayOrder: 2},
			{VersionRootRJ: string(rootA), Language: "JPN", DisplayOrder: 1},
		}},
	}
}

func assertStandalone(t *testing.T, catalog *works.Service, want bool) {
	t.Helper()
	detail, err := catalog.Detail(pageX)
	if err != nil {
		t.Fatal(err)
	}
	r := detail.Relation
	if want {
		if r.Role == nil || *r.Role != works.RoleParent || r.OriginalID == nil || *r.OriginalID != rootA ||
			r.EditionLanguage == nil ||
			*r.EditionLanguage != "CHI_HANS" ||
			r.ParentID != nil {
			t.Fatalf("expected standalone page: %+v", r)
		}
	} else if r.Role == nil || *r.Role != works.RoleOriginal || r.OriginalID != nil || r.ParentID != nil {
		t.Fatalf("unexpected inference: %+v", r)
	}
}

func TestStandalonePageIndependentGroups(t *testing.T) {
	for _, order := range []string{"together", "report first", "list first"} {
		t.Run(order, func(t *testing.T) {
			repo := newTestRepository(t)
			seedWork(t, repo, string(pageX))
			catalog := works.NewService(repo, nil, nil, nil, "")
			save := func(req works.ImportRequest) works.ImportOutcome {
				t.Helper()
				out, err := catalog.Import(pageX, req)
				if err != nil || len(out.Warnings) != 0 {
					t.Fatalf("%+v %v", out, err)
				}
				return out
			}
			req := standaloneGroups()
			switch order {
			case "report first":
				save(works.ImportRequest{Relations: req.Relations})
				assertStandalone(t, catalog, false)
				save(works.ImportRequest{Editions: req.Editions})
			case "list first":
				save(works.ImportRequest{Editions: req.Editions})
				detail, err := catalog.Detail(pageX)
				if err != nil || !detail.Relation.IsEmpty() {
					t.Fatalf("fabricated report: %+v %v", detail, err)
				}
				save(works.ImportRequest{Relations: req.Relations})
			default:
				save(req)
			}
			assertStandalone(t, catalog, true)
			req.Relations.FetchedAt = newer
			save(works.ImportRequest{Relations: req.Relations})
			for _, ignored := range []*works.ImportEditions{
				{Source: "asmr_one", FetchedAt: newest}, {Source: "dlsite", FetchedAt: testStamp},
			} {
				if len(save(works.ImportRequest{Editions: ignored}).Ignored) != 1 {
					t.Fatal("expected ignored list")
				}
			}
			assertStandalone(t, catalog, true)
			var count int
			if err := repo.DB().QueryRow(`
                SELECT count(*) FROM relation_reports r JOIN edition_evidence e USING(subject_rj)
                WHERE r.subject_rj=? AND r.role='original' AND r.fetched_at=? AND e.fetched_at=?
                  AND e.source='dlsite' AND e.first_rj=? AND e.first_language='JPN' AND e.language='CHI_HANS'
                  AND e.problem IS NULL`, pageX, newer, testStamp, rootA).Scan(&count); err != nil || count != 1 {
				t.Fatalf("evidence count %d, %v", count, err)
			}
			save(works.ImportRequest{Editions: &works.ImportEditions{Source: "dlsite", FetchedAt: newest}})
			assertStandalone(t, catalog, false)
		})
	}
}

func TestStandalonePageConflictAndWithdrawal(t *testing.T) {
	for _, tc := range []struct {
		name   string
		id     works.WorkCode
		report works.ImportRelations
	}{
		{"incoming original", "RJ01018470", works.ImportRelations{Role: "parent", OriginalRJ: new(string(pageX))}},
		{"upstream translation", rootA, works.ImportRelations{Role: "child", OriginalRJ: new("RJ01018470")}},
		{"incoming declaration", "RJ01018470", works.ImportRelations{Role: "parent", ChildRJs: []string{string(pageX)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newTestRepository(t)
			seedWork(t, repo, string(pageX))
			catalog := works.NewService(repo, nil, nil, nil, "")
			if _, err := catalog.Import(pageX, standaloneGroups()); err != nil {
				t.Fatal(err)
			}
			tc.report.Source, tc.report.FetchedAt = "dlsite", testStamp
			out, err := catalog.ImportRelationReport(tc.id, tc.report)
			if err != nil || len(out.Warnings) != 1 || out.Warnings[0].Code != works.CodeRelationConflict ||
				out.Warnings[0].WorkID != pageX {
				t.Fatalf("conflict %+v %v", out, err)
			}
			assertStandalone(t, catalog, false)
			if _, err := catalog.ImportRelationReport(
				tc.id,
				works.ImportRelations{Source: "dlsite", FetchedAt: newer, Role: "original"},
			); err != nil {
				t.Fatal(err)
			}
			assertStandalone(t, catalog, true)
		})
	}
}

func TestStandalonePageExplicitOriginalWinsWithWarning(t *testing.T) {
	repo := newTestRepository(t)
	seedWork(t, repo, string(pageX))
	catalog := works.NewService(repo, nil, nil, nil, "")
	if _, refusal := catalog.Import(pageX, standaloneGroups()); refusal != nil {
		t.Fatal(refusal)
	}
	const explicit = "RJ01018239"
	out, refusal := catalog.ImportRelationReport(pageX, works.ImportRelations{
		Source: "dlsite", FetchedAt: newer, Role: "parent", Language: new("CHI_HANS"), OriginalRJ: new(explicit),
	})
	if refusal != nil || len(out.Warnings) != 1 || out.Warnings[0].Code != works.CodeRelationConflict {
		t.Fatalf("conflict: %+v, %v", out, refusal)
	}
	detail, refusal := catalog.Detail(pageX)
	if refusal != nil || detail.Relation.OriginalID == nil || *detail.Relation.OriginalID != explicit ||
		treeRoots(detail) != "[RJ01018239 RJ01018467]" || len(detail.RelationWarnings) != 1 {
		t.Fatalf("explicit original: %+v, %v", detail, refusal)
	}
}

func TestStandalonePageRequiresOneTrustworthyList(t *testing.T) {
	for name, change := range map[string]func(*works.ImportRequest){
		"missing self":          func(r *works.ImportRequest) { r.Editions.Items = r.Editions.Items[1:] },
		"missing order":         func(r *works.ImportRequest) { r.Editions.Items[1].DisplayOrder = 0 },
		"mismatched label":      func(r *works.ImportRequest) { r.Editions.Items[0].Label = new("日本語") },
		"contradictory options": func(r *works.ImportRequest) { r.Editions.Options = []string{"JPN", "CHI_HANS"} },
		"mixed groups":          func(r *works.ImportRequest) { r.Editions.Declarations[1].EditionID = new("another") },
		"tie before deduplication": func(r *works.ImportRequest) {
			r.Editions.Declarations = append(r.Editions.Declarations, works.EditionDeclaration{VersionRootRJ: "RJ01018470", Language: "JPN", DisplayOrder: 1})
		},
		"backup list":       func(r *works.ImportRequest) { r.Editions.Source = "asmr_one" },
		"backup self":       func(r *works.ImportRequest) { r.Relations.Source = "asmr_one" },
		"explicit language": func(r *works.ImportRequest) { r.Relations.Language = new("CHI_HANS") },
		"declares children": func(r *works.ImportRequest) { r.Relations.ChildRJs = []string{"RJ01018470"} },
	} {
		t.Run(name, func(t *testing.T) {
			repo := newTestRepository(t)
			seedWork(t, repo, string(pageX))
			catalog := works.NewService(repo, nil, nil, nil, "")
			req := standaloneGroups()
			if name == "mixed groups" || name == "tie before deduplication" {
				for _, item := range req.Editions.Items {
					req.Editions.Declarations = append(
						req.Editions.Declarations,
						works.EditionDeclaration{ImportEditionItem: item, EditionID: new("same")},
					)
				}
			}
			change(&req)
			out, err := catalog.Import(pageX, req)
			if err != nil {
				t.Fatal(err)
			}
			if name == "tie before deduplication" &&
				(len(out.Warnings) != 1 || out.Warnings[0].Code != works.CodeRelationAmbiguous) {
				t.Fatalf("lost ambiguity: %+v", out)
			}
			assertStandalone(t, catalog, false)
		})
	}
}
