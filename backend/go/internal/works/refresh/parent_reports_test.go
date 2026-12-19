package refresh_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

const reportStamp = "2026-09-27T10:00:00.000000000Z"

// reportSource makes fetched subjects observable while all persistence uses real SQLite.
type reportSource struct {
	mu       sync.Mutex
	reports  map[works.WorkCode]*works.ImportRelations
	failures map[works.WorkCode]bool
	calls    []works.WorkCode
	requests int
	backups  []works.WorkCode
}

func (s *reportSource) FetchDynamic(
	_ context.Context,
	ids []works.WorkCode,
	_ string,
) (map[works.WorkCode]works.ImportRequest, error) {
	s.mu.Lock()
	s.calls = append(s.calls, ids...)
	s.requests++
	s.mu.Unlock()
	out := map[works.WorkCode]works.ImportRequest{}
	for _, id := range ids {
		if s.failures[id] {
			return nil, errors.New("upstream unavailable")
		}
		out[id] = works.ImportRequest{
			Relations:  s.reports[id],
			Statistics: &works.ImportStatistics{FetchedAt: reportStamp},
		}
	}
	return out, nil
}
func (*reportSource) FetchStatic(context.Context, works.WorkCode, string) (refresh.Snapshot, error) {
	return refresh.Snapshot{}, errors.New("no static snapshot")
}
func (s *reportSource) FetchASMR(_ context.Context, id works.WorkCode, _ string) (refresh.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.backups = append(s.backups, id)
	return refresh.Snapshot{}, errors.New("no backup snapshot")
}

func parentReport(role string, parent *string) *works.ImportRelations {
	return &works.ImportRelations{
		Source:    "dlsite",
		FetchedAt: reportStamp,
		Role:      role,
		ParentRJ:  parent,
		Language:  new("CHI_HANS"),
	}
}

func TestRefreshFollowsOnlyEffectiveParentsAndPersistsOnlyReports(t *testing.T) {
	repo, cat := catalog(t, "RJ00000001")
	target, page, original := works.WorkCode("RJ00000001"), works.WorkCode("RJ00000002"), works.WorkCode("RJ00000003")
	child := parentReport("child", new(string(page)))
	child.OriginalRJ = new(string(original))
	parent := parentReport("parent", nil)
	parent.OriginalRJ, parent.ChildRJs = new(string(original)), []string{string(target), "RJ00000004"}
	source := &reportSource{reports: map[works.WorkCode]*works.ImportRelations{target: child, page: parent}}
	result, err := refresh.NewService(cat, repo, source, source).
		Refresh(t.Context(), refresh.Request{WorkCodes: []string{string(target)}, Mode: refresh.RefreshDynamic})
	if err != nil || len(result.Works[0].Issues) != 0 {
		t.Fatalf("refresh: %+v, %v", result, err)
	}
	if !slices.Equal(source.calls, []works.WorkCode{target, page}) {
		t.Fatalf("fetched family beyond parent chain: %v", source.calls)
	}
	detail, refusal := cat.Detail(target)
	if refusal != nil || detail.Relation.ParentID == nil || *detail.Relation.ParentID != page ||
		detail.Relation.OriginalID == nil ||
		*detail.Relation.OriginalID != original {
		t.Fatalf("relation: %+v, %v", detail, refusal)
	}
	states, err := repo.MetadataStates(t.Context(), []works.WorkCode{page, original})
	if err != nil || len(states[page]) != 1 || states[page][works.GroupRelations].Source != works.SourceDLsite ||
		len(states[original]) != 0 {
		t.Fatalf("ancestor metadata persisted: %+v, %v", states, err)
	}
	for _, id := range []works.WorkCode{page, original, "RJ00000004"} {
		if _, refusal := cat.Detail(id); refusal == nil || refusal.Code != works.CodeWorkNotFound {
			t.Fatalf("external work %s persisted: %v", id, refusal)
		}
	}
}

func TestRefreshIgnoresIncomingParentWhenReportIsStaleOrLowerPriority(t *testing.T) {
	for _, tc := range []struct{ name, source, stamp string }{
		{"late", "dlsite", "2026-09-26T10:00:00.000000000Z"},
		{"lower priority", "asmr_one", "2026-09-28T10:00:00.000000000Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, cat := catalog(t, "RJ00000001")
			target, page := works.WorkCode("RJ00000001"), works.WorkCode("RJ00000002")
			if _, err := cat.ImportRelationReport(target, *parentReport("child", new(string(page)))); err != nil {
				t.Fatal(err)
			}
			stale := parentReport("child", new("RJ00000004"))
			stale.Source, stale.FetchedAt = tc.source, tc.stamp
			source := &reportSource{
				reports: map[works.WorkCode]*works.ImportRelations{target: stale, page: parentReport("parent", nil)},
			}
			result, err := refresh.NewService(cat, repo, source, source).
				Refresh(t.Context(), refresh.Request{WorkCodes: []string{string(target)}, Mode: refresh.RefreshDynamic})
			if err != nil || len(result.Works[0].Outcome.Ignored) != 1 ||
				!slices.Equal(source.calls, []works.WorkCode{target, page}) {
				t.Fatalf("stale traversal: %+v, %v, calls=%v", result, err, source.calls)
			}
		})
	}
}

func TestFailedAncestorRefreshKeepsExistingEvidenceAndFollowsItsParent(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing", true: "existing"}[existing], func(t *testing.T) {
			repo, cat := catalog(t, "RJ00000001")
			target, page, upstream := works.WorkCode(
				"RJ00000001",
			), works.WorkCode(
				"RJ00000002",
			), works.WorkCode(
				"RJ00000003",
			)
			if existing {
				if _, err := cat.ImportRelationReport(
					page,
					*parentReport("parent", new(string(upstream))),
				); err != nil {
					t.Fatal(err)
				}
			}
			source := &reportSource{
				reports: map[works.WorkCode]*works.ImportRelations{
					target:   parentReport("child", new(string(page))),
					upstream: parentReport("parent", nil),
				},
				failures: map[works.WorkCode]bool{page: true},
			}
			result, err := refresh.NewService(cat, repo, source, source).
				Refresh(t.Context(), refresh.Request{WorkCodes: []string{string(target)}, Mode: refresh.RefreshDynamic})
			if err != nil || len(result.Works[0].Issues) == 0 {
				t.Fatalf("failure not reported: %+v, %v", result, err)
			}
			states, err := repo.MetadataStates(t.Context(), []works.WorkCode{page})
			if err != nil || (len(states[page]) > 0) != existing {
				t.Fatalf("failed report changed evidence: %+v, %v", states, err)
			}
			want := []works.WorkCode{target, page}
			if existing {
				want = append(want, upstream)
			}
			if !slices.Equal(source.calls, want) {
				t.Fatalf("failure lost stored parent: %v, want %v", source.calls, want)
			}
			if slices.Contains(source.backups, page) {
				t.Fatal("ASMR.one was asked for an edition page")
			}
		})
	}
}

func TestFillMissingCompletesStoredParentChainWithoutRefreshingTarget(t *testing.T) {
	repo, cat := catalog(t, "RJ00000001")
	target, page := works.WorkCode("RJ00000001"), works.WorkCode("RJ00000002")
	_, err := cat.Import(target, works.ImportRequest{
		Core:       &works.ImportCore{Source: "dlsite", FetchedAt: reportStamp, Title: new("existing")},
		Statistics: &works.ImportStatistics{FetchedAt: reportStamp},
		Editions:   &works.ImportEditions{Source: "dlsite", FetchedAt: reportStamp},
		Relations:  parentReport("child", new(string(page))),
	})
	if err != nil {
		t.Fatal(err)
	}
	source := &reportSource{reports: map[works.WorkCode]*works.ImportRelations{page: parentReport("parent", nil)}}
	result, refreshErr := refresh.NewService(cat, repo, source, source).
		Refresh(t.Context(), refresh.Request{WorkCodes: []string{string(target)}, Mode: refresh.FillMissing})
	if refreshErr != nil || len(result.Works[0].Issues) != 0 || !slices.Equal(source.calls, []works.WorkCode{page}) {
		t.Fatalf("missing parent: %+v, %v, calls=%v", result, refreshErr, source.calls)
	}
}

func TestParentReportsAreDeduplicatedAcrossSelectedWorks(t *testing.T) {
	repo, cat := catalog(t, "RJ00000001", "RJ00000002")
	first, second, page := works.WorkCode("RJ00000001"), works.WorkCode("RJ00000002"), works.WorkCode("RJ00000003")
	source := &reportSource{reports: map[works.WorkCode]*works.ImportRelations{
		first: parentReport(
			"child",
			new(string(page)),
		),
		second: parentReport("child", new(string(page))),
		page:   parentReport("parent", nil),
	}}
	result, err := refresh.NewService(cat, repo, source, source).
		Refresh(t.Context(), refresh.Request{WorkCodes: []string{string(first), string(second)}, Mode: refresh.RefreshDynamic})
	if err != nil || len(result.Works) != 2 || !slices.Equal(source.calls, []works.WorkCode{first, second, page}) {
		t.Fatalf("deduplication: %+v, %v, calls=%v", result, err, source.calls)
	}
}

func TestCyclicAncestorReportIsRefusedWithoutLoopingOrLosingTargetEvidence(t *testing.T) {
	repo, cat := catalog(t, "RJ00000001")
	target, page := works.WorkCode("RJ00000001"), works.WorkCode("RJ00000002")
	source := &reportSource{reports: map[works.WorkCode]*works.ImportRelations{
		target: parentReport("child", new(string(page))), page: parentReport("parent", new(string(target))),
	}}
	result, err := refresh.NewService(cat, repo, source, source).
		Refresh(t.Context(), refresh.Request{WorkCodes: []string{string(target)}, Mode: refresh.RefreshDynamic})
	if err != nil || len(result.Works[0].Issues) != 1 || result.Works[0].Issues[0].Code != works.CodeRelationCycle ||
		!slices.Equal(source.calls, []works.WorkCode{target, page}) {
		t.Fatalf("cycle: %+v, %v, calls=%v", result, err, source.calls)
	}
	states, err := repo.MetadataStates(t.Context(), []works.WorkCode{target, page})
	if err != nil || states[target][works.GroupRelations].Source != works.SourceDLsite || len(states[page]) != 0 {
		t.Fatalf("cycle changed committed evidence: %+v, %v", states, err)
	}
}

func TestAncestorOriginalReportKeepsDeclaredChildrenWithoutFetchingEditions(t *testing.T) {
	repo, cat := catalog(t, "RJ00000001")
	target, original, sibling := works.WorkCode(
		"RJ00000001",
	), works.WorkCode(
		"RJ00000002",
	), works.WorkCode(
		"RJ00000003",
	)
	report := parentReport("original", nil)
	report.ChildRJs = []string{string(target), string(sibling)}
	source := &reportSource{reports: map[works.WorkCode]*works.ImportRelations{
		target: parentReport("child", new(string(original))), original: report,
	}}
	result, err := refresh.NewService(cat, repo, source, source).
		Refresh(t.Context(), refresh.Request{WorkCodes: []string{string(target)}, Mode: refresh.RefreshDynamic})
	if err != nil || len(result.Works[0].Issues) != 0 {
		t.Fatalf("refresh: %+v, %v", result, err)
	}
	parent, err := repo.RelationParent(t.Context(), sibling)
	if err != nil || parent == nil || *parent != original {
		t.Fatalf("original declaration lost: %v, %v", parent, err)
	}
	if !slices.Equal(source.calls, []works.WorkCode{target, original}) {
		t.Fatalf("expanded sibling: %v", source.calls)
	}
}

// The number of requests is the contract here: parents share batches.
func TestParentsOfSelectedWorksAreRequestedInBatches(t *testing.T) {
	const count = 201
	codes := make([]string, count)
	reports := map[works.WorkCode]*works.ImportRelations{}
	for i := range codes {
		codes[i] = fmt.Sprintf("RJ%08d", i+1)
		page := fmt.Sprintf("RJ%08d", 1000+i)
		reports[works.WorkCode(codes[i])] = parentReport("child", &page)
		reports[works.WorkCode(page)] = parentReport("parent", nil)
	}
	repo, cat := catalog(t, codes...)
	source := &reportSource{reports: reports}
	result, err := refresh.NewService(cat, repo, source, source).
		Refresh(t.Context(), refresh.Request{WorkCodes: codes, Mode: refresh.RefreshDynamic})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range result.Works {
		if len(item.Issues) != 0 {
			t.Fatalf("issues: %+v", item)
		}
	}
	if source.requests != 4 || len(source.calls) != 2*count {
		t.Fatalf("%d requests for %d numbers", source.requests, len(source.calls))
	}
	states, err := repo.MetadataStates(t.Context(), []works.WorkCode{"RJ00001000", "RJ00001200"})
	if err != nil || len(states["RJ00001000"]) != 1 || len(states["RJ00001200"]) != 1 {
		t.Fatalf("parent reports not stored: %+v, %v", states, err)
	}
}

func TestFillMissingDoesNotRequestStoredParents(t *testing.T) {
	repo, cat := catalog(t, "RJ00000001")
	target, page := works.WorkCode("RJ00000001"), works.WorkCode("RJ00000002")
	if _, err := cat.ImportRelationReport(page, *parentReport("parent", nil)); err != nil {
		t.Fatal(err)
	}
	source := &reportSource{
		reports: map[works.WorkCode]*works.ImportRelations{target: parentReport("child", new(string(page)))},
	}
	if _, err := refresh.NewService(cat, repo, source, source).
		Refresh(t.Context(), refresh.Request{WorkCodes: []string{string(target)}, Mode: refresh.FillMissing}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(source.calls, []works.WorkCode{target}) {
		t.Fatalf("requested a stored parent: %v", source.calls)
	}
}

func TestDynamicRefreshThroughDeletedStandalonePage(t *testing.T) {
	const page, original works.WorkCode = "RJ01018467", "RJ01018238"
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "new weak report", true: "unavailable"}[fail], func(t *testing.T) {
			repo, cat := catalog(t, string(translation), string(familySibling))
			execSQL(t, repo, "INSERT INTO works(id,collected_at,updated_at) VALUES(?, 'now', 'now')", page)
			if _, refusal := cat.Import(page, works.ImportRequest{
				Relations: &works.ImportRelations{Source: "dlsite", FetchedAt: reportStamp, Role: "original"},
				Editions: &works.ImportEditions{
					Source:    "dlsite",
					FetchedAt: reportStamp,
					Items: []works.ImportEditionItem{
						{VersionRootRJ: string(original), Language: "JPN", DisplayOrder: 1},
						{VersionRootRJ: string(page), Language: "CHI_HANS", DisplayOrder: 2},
					},
				},
			}); refusal != nil {
				t.Fatal(refusal)
			}
			if refusal := cat.Delete(page); refusal != nil {
				t.Fatal(refusal)
			}
			source := &reportSource{
				reports: map[works.WorkCode]*works.ImportRelations{
					translation:   parentReport("child", new(string(page))),
					familySibling: parentReport("child", new(string(page))),
					page:          {Source: "dlsite", FetchedAt: "2026-09-28T10:00:00.000000000Z", Role: "original"},
				},
				failures: map[works.WorkCode]bool{page: fail},
			}
			result, err := refresh.NewService(cat, repo, source, source).Refresh(t.Context(), refresh.Request{
				WorkCodes: []string{string(translation), string(familySibling)}, Mode: refresh.RefreshDynamic,
			})
			if err != nil || !slices.Equal(source.calls, []works.WorkCode{translation, familySibling, page}) ||
				rowCount(t, repo, "works") != 2 || rowCount(t, repo, "work_language_editions") != 0 {
				t.Fatalf("calls %v, result %+v, %v", source.calls, result, err)
			}
			for _, item := range result.Works {
				d, refusal := cat.Detail(item.WorkCode)
				if refusal != nil || (len(item.Issues) != 0) != fail || d.Relation.ParentID == nil ||
					*d.Relation.ParentID != page || d.Relation.OriginalID == nil || *d.Relation.OriginalID != original {
					t.Fatalf("item %+v detail %+v %v", item, d, refusal)
				}
			}
		})
	}
}
