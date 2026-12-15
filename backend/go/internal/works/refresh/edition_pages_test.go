package refresh_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

// pageSource answers the selected works' dynamic request and records every
// request for other numbers, which are edition page checks here.
type pageSource struct {
	selected []works.WorkCode
	listed   []works.WorkCode
	fail     func(batch int) error
	checks   [][]works.WorkCode
}

func (s *pageSource) FetchDynamic(
	_ context.Context,
	ids []works.WorkCode,
	_ string,
) (map[works.WorkCode]works.ImportRequest, error) {
	out := map[works.WorkCode]works.ImportRequest{}
	if slices.Contains(s.selected, ids[0]) {
		for _, id := range ids {
			out[id] = works.ImportRequest{
				Statistics: &works.ImportStatistics{FetchedAt: "2026-01-01T00:00:00.000000000Z"},
				Relations: &works.ImportRelations{
					Source: "dlsite", FetchedAt: "2026-01-01T00:00:00.000000000Z", Role: "original",
				},
			}
		}
		return out, nil
	}
	s.checks = append(s.checks, ids)
	if s.fail != nil {
		if err := s.fail(len(s.checks)); err != nil {
			return nil, err
		}
	}
	for _, id := range ids {
		if slices.Contains(s.listed, id) {
			out[id] = works.ImportRequest{
				Statistics: &works.ImportStatistics{FetchedAt: "2026-01-01T00:00:00.000000000Z"},
			}
		}
	}
	return out, nil
}

func (*pageSource) FetchStatic(context.Context, works.WorkCode, string) (refresh.Snapshot, error) {
	return refresh.Snapshot{}, errors.New("static unavailable")
}

func (*pageSource) FetchASMR(context.Context, works.WorkCode, string) (refresh.Snapshot, error) {
	return refresh.Snapshot{}, errors.New("backup unavailable")
}

func importPages(t *testing.T, cat *works.Service, id works.WorkCode, hans, hant string) {
	t.Helper()
	if _, err := cat.Import(id, works.ImportRequest{Editions: &works.ImportEditions{
		Source: "dlsite", FetchedAt: "2020-01-01T00:00:00.000000000Z",
		Items: []works.ImportEditionItem{
			{VersionRootRJ: string(id), Language: "JPN", DisplayOrder: 1},
			{VersionRootRJ: hans, Language: "CHI_HANS", DisplayOrder: 2},
			{VersionRootRJ: hant, Language: "CHI_HANT", DisplayOrder: 3},
		},
	}}); err != nil {
		t.Fatal(err)
	}
}

// listing renders a work's stored edition list as page=listed|unlisted|unknown.
func listing(t *testing.T, cat *works.Service, id works.WorkCode) string {
	t.Helper()
	detail, err := cat.Detail(id)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, edition := range detail.Editions {
		state := "unknown"
		if edition.Listed != nil {
			state = map[bool]string{true: "listed", false: "unlisted"}[*edition.Listed]
		}
		out = append(out, string(edition.VersionRootRJ)+"="+state)
	}
	return fmt.Sprint(out)
}

func TestRefreshChecksSharedEditionPagesOnce(t *testing.T) {
	for _, mode := range []refresh.Mode{refresh.FillMissing, refresh.RefreshDynamic, refresh.RefreshAll} {
		t.Run(string(mode), func(t *testing.T) {
			repo, cat := catalog(t, "RJ000001", "RJ000002", "RJ000003")
			importPages(t, cat, "RJ00000001", "RJ00000011", "RJ00000012")
			importPages(t, cat, "RJ00000002", "RJ00000011", "RJ00000013")
			importPages(t, cat, "RJ00000003", "RJ00000011", "RJ00000014")
			source := &pageSource{
				selected: []works.WorkCode{"RJ00000001", "RJ00000002"},
				listed:   []works.WorkCode{"RJ00000011"},
			}
			if _, err := refresh.NewService(cat, repo, source, source).Refresh(t.Context(), refresh.Request{
				WorkCodes: []string{"RJ000001", "RJ000002"}, Mode: mode,
			}); err != nil {
				t.Fatal(err)
			}
			want := [][]works.WorkCode{{"RJ00000011", "RJ00000012", "RJ00000013"}}
			if !reflect.DeepEqual(source.checks, want) {
				t.Fatalf("checks = %v, want %v", source.checks, want)
			}
			for id, want := range map[works.WorkCode]string{
				"RJ00000001": "[RJ00000001=unknown RJ00000011=listed RJ00000012=unlisted]",
				"RJ00000002": "[RJ00000002=unknown RJ00000011=listed RJ00000013=unlisted]",
				// Not refreshed, but it names a page that was checked.
				"RJ00000003": "[RJ00000003=unknown RJ00000011=listed RJ00000014=unknown]",
			} {
				if got := listing(t, cat, id); got != want {
					t.Errorf("%s = %s, want %s", id, got, want)
				}
			}
			if _, err := cat.Detail("RJ00000011"); err == nil || err.Code != works.CodeWorkNotFound {
				t.Errorf("a checked page became a work: %v", err)
			}
		})
	}
}

func TestEditionPageCheckFollowsTheSourceAndSurvivesFailure(t *testing.T) {
	repo, cat := catalog(t, "RJ000001")
	importPages(t, cat, "RJ00000001", "RJ00000011", "RJ00000012")
	source := &pageSource{selected: []works.WorkCode{"RJ00000001"}}
	svc := refresh.NewService(cat, repo, source, source)
	run := func(want string) {
		t.Helper()
		result, err := svc.Refresh(t.Context(), refresh.Request{
			WorkCodes: []string{"RJ000001"}, Mode: refresh.RefreshDynamic,
		})
		if err != nil || len(result.Works) != 1 || len(result.Works[0].Issues) != 0 {
			t.Fatalf("refresh: %+v, %v", result, err)
		}
		if got := listing(t, cat, "RJ00000001"); got != want {
			t.Fatalf("listing = %s, want %s", got, want)
		}
	}
	// No page at all: the source's empty answer is a result, not a failure.
	run("[RJ00000001=unknown RJ00000011=unlisted RJ00000012=unlisted]")
	source.listed = []works.WorkCode{"RJ00000011"}
	run("[RJ00000001=unknown RJ00000011=listed RJ00000012=unlisted]")
	source.listed, source.fail = nil, func(int) error { return errors.New("offline") }
	run("[RJ00000001=unknown RJ00000011=listed RJ00000012=unlisted]")
}

// pageStates replaces the stored edition pages of a real catalog.
type pageStates struct {
	refresh.States

	pages    []works.WorkCode
	stored   []works.WorkCode
	storeErr error
}

func (s *pageStates) ChineseEditionPages(context.Context, []works.WorkCode) ([]works.WorkCode, error) {
	return s.pages, nil
}

func (s *pageStates) SetEditionPagesListed(_ context.Context, checked, _ []works.WorkCode) error {
	s.stored = append(s.stored, checked...)
	return s.storeErr
}

func TestEditionPageBatchesFailIndependentlyButStorageErrorsReturn(t *testing.T) {
	repo, cat := catalog(t, "RJ000001")
	states := &pageStates{States: repo}
	for n := range 201 {
		states.pages = append(states.pages, works.WorkCode(fmt.Sprintf("RJ%08d", 1000+n)))
	}
	source := &pageSource{selected: []works.WorkCode{"RJ00000001"}, fail: func(batch int) error {
		if batch == 1 {
			return errors.New("offline")
		}
		return nil
	}}
	svc := refresh.NewService(cat, states, source, source)
	req := refresh.Request{WorkCodes: []string{"RJ000001"}, Mode: refresh.RefreshDynamic}
	if _, err := svc.Refresh(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if len(source.checks) != 2 || len(source.checks[0]) != 200 || !slices.Equal(states.stored, states.pages[200:]) {
		t.Fatalf("%d batches, stored %v", len(source.checks), states.stored)
	}
	states.storeErr = errors.New("disk full")
	if result, err := svc.Refresh(t.Context(), req); !errors.Is(err, states.storeErr) || len(result.Works) != 1 {
		t.Fatalf("storage error: %+v, %v", result, err)
	}
}
