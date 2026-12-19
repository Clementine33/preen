package sqlite_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Clementine33/preen/backend/internal/cleanup"
	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

func TestRescanRetainsEditionFreshnessWithoutCompletingList(t *testing.T) {
	repo := newTestRepository(t)
	catalog := works.NewService(repo, nil, nil, nil, "")
	seedWork(t, repo, string(rootA))
	seedWork(t, repo, string(pageX))
	saveCleanupReport(t, repo, string(rootA), works.ImportRelations{Role: "original"})
	req := standaloneGroups()
	req.Editions.FetchedAt = newer
	if _, refusal := catalog.Import(pageX, req); refusal != nil {
		t.Fatal(refusal)
	}
	if refusal := catalog.Delete(rootA); refusal != nil {
		t.Fatal(refusal)
	}
	assertStandalone(t, catalog, true)
	child := seedWork(t, repo, "RJ00000002")
	saveCleanupReport(t, repo, string(child), works.ImportRelations{Role: "child", ParentRJ: new(string(pageX))})
	if refusal := catalog.Delete(pageX); refusal != nil {
		t.Fatal(refusal)
	}
	ids, err := repo.CleanupCandidates(t.Context(), cleanup.RelationReports, time.Now(), nil)
	if err != nil || !slices.Equal(ids, []string{string(rootA)}) {
		t.Fatalf("only the original report should be removable: %v %v", ids, err)
	}
	startCatalogRun(t, repo)
	if err = repo.CleanupBatch(t.Context(), "catalog", cleanup.RelationReports, time.Now(), ids); err != nil {
		t.Fatal(err)
	}
	d, refusal := catalog.Detail(child)
	if refusal != nil || d.Relation.ParentID == nil || *d.Relation.ParentID != pageX ||
		d.Relation.OriginalID == nil || *d.Relation.OriginalID != rootA {
		t.Fatalf("external parent after cleanup: %+v %v", d, refusal)
	}
	lib, err := repo.CreateLibrary("music", "/music")
	if err != nil {
		t.Fatal(err)
	}
	stageDir(t, repo, "scan", "/music", string(pageX))
	if _, err = repo.MergeStaging("scan", lib.ID, "/music"); err != nil {
		t.Fatal(err)
	}
	assertStandalone(t, catalog, true)
	for _, tc := range []struct{ source, at, reason string }{
		{"dlsite", testStamp, works.ReasonStaleFetchedAt},
		{"dlsite", newer, works.ReasonStaleFetchedAt},
		{"asmr_one", newest, works.ReasonLowerPrioritySource},
	} {
		in := works.ImportRequest{Editions: &works.ImportEditions{Source: tc.source, FetchedAt: tc.at}}
		valid, refusal := works.ValidateImport(pageX, in)
		if refusal != nil {
			t.Fatal(refusal)
		}
		r, tree, previewErr := repo.PreviewRelations(t.Context(), valid)
		if previewErr != nil || r.OriginalID == nil || *r.OriginalID != rootA || len(tree) != 2 {
			t.Fatalf("preview %+v %+v %v", r, tree, previewErr)
		}
		out, refusal := catalog.Import(pageX, in)
		if refusal != nil || len(out.Ignored) != 1 || out.Ignored[0].Reason != tc.reason {
			t.Fatalf("import %+v %v", out, refusal)
		}
		assertStandalone(t, catalog, true)
	}
	states, err := repo.MetadataStates(t.Context(), []works.WorkCode{pageX})
	if err != nil || len(states[pageX]) != 1 || states[pageX][works.GroupRelations].Source != works.SourceDLsite ||
		countRows(t, repo, "work_language_editions") != 0 {
		t.Fatalf("expected only the report: %+v %v", states, err)
	}
	req.Editions.FetchedAt = newest
	if _, refusal := catalog.Import(pageX, works.ImportRequest{Editions: req.Editions}); refusal != nil ||
		countRows(t, repo, "work_language_editions") != 2 {
		t.Fatalf("fresh list: %v", refusal)
	}
}

func TestFillMissingRestoresPreviewedEditionsAfterRescan(t *testing.T) {
	for _, test := range []string{"same fetch", "older preview", "conflicting preview"} {
		t.Run(test, func(t *testing.T) {
			repo := newTestRepository(t)
			catalog := works.NewService(repo, nil, nil, nil, "")
			now := time.Now().UTC()
			cached := now.Add(-2 * time.Hour)
			source := historicalSource{at: cached.Format(works.TimestampFormat)}
			if _, err := refresh.NewPreviewer(repo, source).Preview(t.Context(), rootA); err != nil {
				t.Fatal(err)
			}
			seedWork(t, repo, string(rootA))
			report := now.Add(-time.Hour)
			source.at = report.Format(works.TimestampFormat)
			fill := func() {
				t.Helper()
				item := source.run(t, repo, refresh.FillMissing, string(rootA))[0]
				if len(item.Issues) != 0 || len(item.Outcome.Ignored) != 0 ||
					countRows(t, repo, "work_language_editions") != 2 {
					t.Fatalf("missing editions: %+v", item)
				}
			}
			fill()
			want := cached
			switch test {
			case "older preview":
				group := standaloneGroups().Editions
				group.FetchedAt = source.at
				if _, err := catalog.Import(rootA, works.ImportRequest{Editions: group}); err != nil {
					t.Fatal(err)
				}
				want = now
			case "conflicting preview":
				data, ok, err := repo.PreviewSnapshot(t.Context(), rootA, "zh-cn", time.Time{})
				if err != nil || !ok {
					t.Fatalf("preview: %v, %v", ok, err)
				}
				data.Editions.Items = nil
				if err = repo.SavePreviewSnapshot(t.Context(), rootA, "zh-cn", data, time.Time{}); err != nil {
					t.Fatal(err)
				}
				want = now
			}
			if refusal := catalog.Delete(rootA); refusal != nil {
				t.Fatal(refusal)
			}
			lib, err := repo.CreateLibrary("music", "/music")
			if err != nil {
				t.Fatal(err)
			}
			stageDir(t, repo, "scan", "/music", string(rootA))
			if _, err = repo.MergeStaging("scan", lib.ID, "/music"); err != nil {
				t.Fatal(err)
			}
			source.at = now.Format(works.TimestampFormat)
			fill()
			states, err := repo.MetadataStates(t.Context(), []works.WorkCode{rootA})
			if err != nil || states[rootA][works.GroupEditions].FetchedAt != want.UnixNano() ||
				states[rootA][works.GroupRelations].FetchedAt != report.UnixNano() {
				t.Fatalf("restored list and retained report: %+v, %v", states, err)
			}
		})
	}
}

func TestCleanupEditionEvidenceFollowsLastOwner(t *testing.T) {
	repo := newTestRepository(t)
	catalog := works.NewService(repo, nil, nil, nil, "")
	for _, id := range []works.WorkCode{rootA, pageX, "RJ01018470", "RJ01018471"} {
		seedWork(t, repo, string(id))
		req := standaloneGroups()
		if id == rootA {
			// Opposing weak directions make the two reports mutually dependent.
			req.Editions.Items[0].DisplayOrder, req.Editions.Items[1].DisplayOrder = 1, 2
		} else if id != pageX {
			req.Relations = nil
		}
		if _, refusal := catalog.Import(id, req); refusal != nil {
			t.Fatal(refusal)
		}
	}
	if refusal := catalog.Delete("RJ01018471"); refusal != nil || countRows(t, repo, "edition_evidence") != 3 {
		t.Fatalf("single deletion: %v", refusal)
	}
	svc := catalogCleanup(t, repo)
	preview, err := svc.Preview(t.Context(), []cleanup.Category{cleanup.Works, cleanup.RelationReports})
	if err != nil || preview.Candidates[cleanup.Works] != 3 || preview.Candidates[cleanup.RelationReports] != 2 {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	startCatalogRun(t, repo)
	if err = repo.CleanupBatch(t.Context(), "catalog", cleanup.Works, time.Now(),
		[]string{string(rootA), string(pageX), "RJ01018470"}); err != nil {
		t.Fatal(err)
	}
	if countRows(t, repo, "edition_evidence") != 2 || countRows(t, repo, "work_language_editions") != 0 {
		t.Fatal("only static evidence with independent reports should remain")
	}
	groups, err := repo.CleanupGroups(t.Context(), cleanup.RelationReports, []string{string(pageX), string(rootA)})
	if err != nil || len(groups) != 1 || len(groups[0]) != 2 {
		t.Fatalf("split mutual dependencies: %v %v", groups, err)
	}
	if err = repo.CleanupBatch(t.Context(), "catalog", cleanup.RelationReports, time.Now(), groups[0]); err != nil {
		t.Fatal(err)
	}
	run, err := repo.ReadCleanupRun(t.Context())
	if err != nil || run.Counts[cleanup.Works] != (cleanup.Count{Checked: 3, Deleted: 3}) ||
		run.Counts[cleanup.RelationReports] != (cleanup.Count{Checked: 2, Deleted: 2}) ||
		countRows(t, repo, "edition_evidence") != 0 || countRows(t, repo, "relation_reports") != 0 {
		t.Fatalf("cleanup: %+v %v", run, err)
	}
}

func TestCleanupRechecksClaimsOnProposedOriginal(t *testing.T) {
	for _, known := range []bool{false, true} {
		t.Run(map[bool]string{false: "blocked", true: "accepted"}[known], func(t *testing.T) {
			repo := newTestRepository(t)
			catalog := works.NewService(repo, nil, nil, nil, "")
			if known {
				saveCleanupReport(t, repo, string(rootA), works.ImportRelations{Role: "original"})
			}
			saveCleanupReport(
				t,
				repo,
				"RJ00000002",
				works.ImportRelations{Role: "parent", ChildRJs: []string{string(rootA)}},
			)
			saveCleanupReport(t, repo, "RJ01018470", works.ImportRelations{Role: "original"})
			stale, err := repo.CleanupCandidates(t.Context(), cleanup.RelationReports, time.Now(), nil)
			if err != nil {
				t.Fatal(err)
			}
			seedWork(t, repo, string(pageX))
			req := standaloneGroups()
			req.Editions.Items = append(req.Editions.Items, works.ImportEditionItem{
				VersionRootRJ: "RJ01018470", Language: "CHI_HANT", DisplayOrder: 3,
			})
			if _, refusal := catalog.Import(pageX, req); refusal != nil {
				t.Fatal(refusal)
			}
			assertStandalone(t, catalog, known)
			before, refusal := catalog.Detail(pageX)
			if refusal != nil || len(before.RelationWarnings) != 1 {
				t.Fatalf("before %+v %v", before, refusal)
			}
			ids, err := repo.CleanupCandidates(t.Context(), cleanup.RelationReports, time.Now(), nil)
			if err != nil || !slices.Equal(ids, []string{"RJ01018470"}) {
				t.Fatalf("unexpected candidates: %v %v", ids, err)
			}
			startCatalogRun(t, repo)
			if err = repo.CleanupBatch(t.Context(), "catalog", cleanup.RelationReports, time.Now(), stale); err != nil {
				t.Fatal(err)
			}
			after, refusal := catalog.Detail(pageX)
			if refusal != nil || !reflect.DeepEqual(before.RelationWarnings, after.RelationWarnings) ||
				!reflect.DeepEqual(before.Relation, after.Relation) ||
				countRows(t, repo, "relation_reports") != len(stale) {
				t.Fatalf("after %+v %v", after, refusal)
			}
		})
	}
}
