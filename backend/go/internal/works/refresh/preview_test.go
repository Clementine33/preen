package refresh_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
	"github.com/Clementine33/preen/backend/internal/workset"
)

// The previewed family: an original, its two edition pages and a translation.
const (
	familyOriginal = works.WorkCode("RJ00000010")
	hansPage       = works.WorkCode("RJ00000011")
	hantPage       = works.WorkCode("RJ00000012")
	translation    = works.WorkCode("RJ00000013")
	familySibling  = works.WorkCode("RJ00000014")
)

// previewSource answers both DLsite channels for the family and records requests.
type previewSource struct {
	mu        sync.Mutex
	at        string
	reports   map[works.WorkCode]works.ImportRelations
	noDynamic map[works.WorkCode]bool
	staticErr map[string]error
	// bare names the static answer (number:locale) that carries no relation report.
	bare      string
	unlisted  []works.WorkCode
	checkErr  error
	statics   []string
	dynamics  [][]works.WorkCode
	unsettled bool
}

func newPreviewSource() *previewSource {
	report := func(role, language string, original, parent works.WorkCode, children ...string) works.ImportRelations {
		out := works.ImportRelations{Source: "dlsite", Role: role, ChildRJs: children}
		if language != "" {
			out.Language = &language
		}
		if original != "" {
			out.OriginalRJ = new(string(original))
		}
		if parent != "" {
			out.ParentRJ = new(string(parent))
		}
		return out
	}
	return &previewSource{
		at: time.Now().UTC().Add(-time.Hour).Format(works.TimestampFormat),
		reports: map[works.WorkCode]works.ImportRelations{
			familyOriginal: report("original", "", "", ""),
			hansPage:       report("parent", "CHI_HANS", familyOriginal, "", string(translation)),
			hantPage:       report("parent", "CHI_HANT", familyOriginal, ""),
			translation:    report("child", "CHI_HANS", familyOriginal, hansPage),
		},
		noDynamic: map[works.WorkCode]bool{}, staticErr: map[string]error{},
	}
}

func (s *previewSource) FetchStatic(_ context.Context, id works.WorkCode, locale string) (refresh.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := string(id) + ":" + locale
	s.statics = append(s.statics, key)
	if err := s.staticErr[key]; err != nil {
		return refresh.Snapshot{}, err
	}
	report, known := s.reports[id]
	if !known {
		return refresh.Snapshot{}, refresh.ErrSourceWorkNotFound
	}
	report.FetchedAt = s.at
	relations := &report
	if key == s.bare {
		relations = nil
	}
	return refresh.Snapshot{Unsettled: s.unsettled,
		Core: &works.ImportCore{
			Source: "dlsite", FetchedAt: s.at, Title: new("title " + key),
			Circle:      &works.ImportCircle{Name: "circle " + key},
			VoiceActors: []works.ImportVoiceActor{{Name: "voice"}},
			Tags:        []works.ImportTag{{SourceTagID: new("1"), Name: "tag " + locale}},
		},
		Relations: relations,
		Editions: &works.ImportEditions{Source: "dlsite", FetchedAt: s.at, Items: []works.ImportEditionItem{
			{VersionRootRJ: string(familyOriginal), Language: "JPN", DisplayOrder: 1},
			{VersionRootRJ: string(hansPage), Language: "CHI_HANS", DisplayOrder: 2},
			{VersionRootRJ: string(hantPage), Language: "CHI_HANT", DisplayOrder: 3},
		}}}, nil
}

func (s *previewSource) FetchDynamic(
	_ context.Context, ids []works.WorkCode, _ string,
) (map[works.WorkCode]works.ImportRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dynamics = append(s.dynamics, ids)
	if s.checkErr != nil {
		return nil, s.checkErr
	}
	out := map[works.WorkCode]works.ImportRequest{}
	for _, id := range ids {
		if slices.Contains(s.unlisted, id) {
			continue
		}
		data := works.ImportRequest{Statistics: &works.ImportStatistics{FetchedAt: s.at, DLCount: new(7)}}
		if report, known := s.reports[id]; known && !s.noDynamic[id] {
			report.FetchedAt = s.at
			data.Relations = &report
		}
		out[id] = data
	}
	return out, nil
}

func (*previewSource) FetchASMR(context.Context, works.WorkCode, string) (refresh.Snapshot, error) {
	return refresh.Snapshot{}, errors.New("no backup")
}

func (s *previewSource) reset() { s.statics, s.dynamics = nil, nil }

func preview(t *testing.T, repo *sqlite.Repository, source refresh.DLsite, id works.WorkCode) refresh.Preview {
	t.Helper()
	out, err := refresh.NewPreviewer(repo, source).Preview(t.Context(), id)
	if err != nil {
		t.Fatalf("preview %s: %v", id, err)
	}
	return out
}

// tree renders each slot as root[translations], with * on held numbers.
func tree(p refresh.Preview) string {
	name := func(n works.TreeNode) string {
		if n.Held {
			return string(n.RJ)[8:] + "*"
		}
		return string(n.RJ)[8:]
	}
	slots := []string{}
	for _, slot := range p.EditionTree {
		kids := []string{}
		for _, kid := range slot.Translations {
			kids = append(kids, name(kid))
		}
		slots = append(slots, slot.Language+":"+name(slot.Root)+fmt.Sprint(kids))
	}
	return strings.Join(slots, " ")
}

func setTagLocale(t *testing.T, repo *sqlite.Repository, locale string) {
	t.Helper()
	execSQL(t, repo, `INSERT INTO common_settings(operation_type,settings_json,updated_at) VALUES(?,?,'now')`,
		refresh.Kind, `{"mode":"fill_missing","locale":"`+locale+`","download_cover":false}`)
}

func execSQL(t *testing.T, repo *sqlite.Repository, query string, args ...any) {
	t.Helper()
	if _, err := repo.DB().Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func rowCount(t *testing.T, repo *sqlite.Repository, table string) int {
	t.Helper()
	var n int
	if err := repo.DB().QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPreviewFollowsRefreshLanguageAndCircleRules(t *testing.T) {
	const all = "JPN:10[] CHI_HANS:11[13] CHI_HANT:12[]"
	for _, tc := range []struct {
		id                  works.WorkCode
		locale              string
		title, circle, tree string
		statics             []string
	}{
		{
			translation, "", "title RJ00000013:zh-cn", "circle RJ00000010:ja-jp", all,
			[]string{"RJ00000013:zh-cn", "RJ00000010:ja-jp"},
		},
		{
			translation, "ja-jp", "title RJ00000013:zh-cn", "circle RJ00000010:ja-jp", all,
			[]string{"RJ00000013:ja-jp", "RJ00000013:zh-cn", "RJ00000010:ja-jp"},
		},
		{
			hansPage, "zh-tw", "title RJ00000011:zh-cn", "circle RJ00000010:ja-jp", all,
			[]string{"RJ00000011:zh-tw", "RJ00000011:zh-cn", "RJ00000010:ja-jp"},
		},
		{
			familyOriginal, "", "title RJ00000010:ja-jp", "circle RJ00000010:ja-jp",
			"JPN:10[] CHI_HANS:11[] CHI_HANT:12[]",
			[]string{"RJ00000010:zh-cn", "RJ00000010:ja-jp"},
		},
		{
			familyOriginal, "ja-jp", "title RJ00000010:ja-jp", "circle RJ00000010:ja-jp",
			"JPN:10[] CHI_HANS:11[] CHI_HANT:12[]",
			[]string{"RJ00000010:ja-jp"},
		},
	} {
		t.Run(string(tc.id)+tc.locale, func(t *testing.T) {
			repo, _ := catalog(t)
			tag := "tag zh-cn"
			if tc.locale != "" {
				setTagLocale(t, repo, tc.locale)
				tag = "tag " + tc.locale
			}
			source := newPreviewSource()
			first := preview(t, repo, source, tc.id)
			if *first.Core.Title != tc.title || first.Core.Circle.Name != tc.circle || first.Core.Tags[0].Name != tag ||
				tree(first) != tc.tree {
				t.Fatalf("preview = %s / %s / %s / %s",
					*first.Core.Title, first.Core.Circle.Name, first.Core.Tags[0].Name, tree(first))
			}
			if !slices.Equal(source.statics, tc.statics) || len(source.dynamics) != 1 {
				t.Fatalf("requests = %v, %v", source.statics, source.dynamics)
			}
			source.reset()
			if second := preview(t, repo, source, tc.id); !reflect.DeepEqual(first, second) {
				t.Fatalf("second preview = %+v, want %+v", second, first)
			}
			if len(source.statics)+len(source.dynamics) != 0 {
				t.Fatalf("second preview sent %v, %v", source.statics, source.dynamics)
			}
			for _, table := range []string{"works", "relation_reports", "relation_declared_children"} {
				if n := rowCount(t, repo, table); n != 0 {
					t.Errorf("preview wrote %d rows to %s", n, table)
				}
			}
		})
	}
}

func TestPreviewReadsTheCatalogLiveAndKeepsItsKnownTranslations(t *testing.T) {
	repo, cat := catalog(t)
	source := newPreviewSource()
	if got := preview(t, repo, source, translation); got.EditionTree[1].Held {
		t.Fatalf("tree = %s", tree(got))
	}
	execSQL(t, repo, `INSERT INTO works(id,collected_at,updated_at) VALUES(?,'now','now'),(?,'now','now')`,
		familyOriginal, familySibling)
	execSQL(t, repo, `INSERT INTO work_copies SELECT 'copy',?,id,'work','now' FROM libraries`, familySibling)
	if _, err := cat.ImportRelationReport(familySibling, works.ImportRelations{
		Source: "dlsite", FetchedAt: reportStamp, Role: "child",
		Language: new("CHI_HANS"), OriginalRJ: new(string(familyOriginal)), ParentRJ: new(string(hansPage)),
	}); err != nil {
		t.Fatal(err)
	}
	got := preview(t, repo, source, translation)
	if tree(got) != "JPN:10[] CHI_HANS:11[13 14*] CHI_HANT:12[]" || !got.EditionTree[1].Held ||
		!got.EditionTree[0].Root.IsWork {
		t.Fatalf("live tree = %s", tree(got))
	}
}

func TestPreviewUsesStoredDeclarationsOnlyWhenMissing(t *testing.T) {
	for _, tc := range []struct {
		name     string
		children []string
		noList   bool
		want     string
	}{
		{"missing children", nil, false, "JPN:10[] CHI_HANS:11*[13] CHI_HANT:12[]"},
		{"new children", []string{string(familySibling)}, false, "JPN:10[] CHI_HANS:11*[14] CHI_HANT:12[]"},
		{"missing list", nil, true, "JPN:10[] CHI_HANS:11*[13] CHI_HANT:12[]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, cat := catalog(t, string(hansPage))
			source := newPreviewSource()
			snapshot, err := source.FetchStatic(t.Context(), hansPage, "zh-cn")
			if err != nil {
				t.Fatal(err)
			}
			if _, refusal := cat.Import(hansPage, snapshot.ImportRequest); refusal != nil {
				t.Fatal(refusal)
			}
			snapshot.Relations.FetchedAt = time.Now().UTC().Format(works.TimestampFormat)
			snapshot.Relations.ChildRJs = tc.children
			if tc.noList {
				snapshot.Editions = nil
			}
			if err := repo.SavePreviewSnapshot(t.Context(), hansPage, "zh-cn", snapshot, time.Time{}); err != nil {
				t.Fatal(err)
			}
			if got := tree(preview(t, repo, source, hansPage)); got != tc.want {
				t.Fatalf("tree = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestPreviewListingCheck(t *testing.T) {
	repo, _ := catalog(t)
	source := newPreviewSource()
	source.unlisted, source.checkErr = []works.WorkCode{hansPage, hantPage}, errors.New("offline")
	want := "JPN:10[] CHI_HANS:11[13] CHI_HANT:12[]"
	if got := tree(preview(t, repo, source, translation)); got != want {
		t.Fatalf("failed check: tree = %s", got)
	}
	// The failure was not kept, so the check runs again. The own parent stays.
	source.checkErr = nil
	source.reset()
	if got := tree(preview(t, repo, source, translation)); got != "JPN:10[] CHI_HANS:11[13]" {
		t.Fatalf("unlisted page: tree = %s", got)
	}
	if len(source.statics) != 0 || !reflect.DeepEqual(source.dynamics, [][]works.WorkCode{{hansPage, hantPage}}) {
		t.Fatalf("requests = %v, %v", source.statics, source.dynamics)
	}
}

func TestPreviewFailures(t *testing.T) {
	offline := errors.New("offline")
	t.Run("unknown number", func(t *testing.T) {
		repo, _ := catalog(t)
		_, err := refresh.NewPreviewer(repo, newPreviewSource()).Preview(t.Context(), "RJ00000099")
		if !errors.Is(err, refresh.ErrSourceWorkNotFound) || rowCount(t, repo, "source_preview_snapshots") != 0 {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("title snapshot fails after the tag snapshot was kept", func(t *testing.T) {
		repo, _ := catalog(t)
		setTagLocale(t, repo, "ja-jp")
		source := newPreviewSource()
		source.staticErr["RJ00000013:zh-cn"] = refresh.ErrSourceWorkNotFound
		_, err := refresh.NewPreviewer(repo, source).Preview(t.Context(), translation)
		if !errors.Is(err, refresh.ErrSourceUnavailable) || errors.Is(err, refresh.ErrSourceWorkNotFound) {
			t.Fatalf("err = %v", err)
		}
		delete(source.staticErr, "RJ00000013:zh-cn")
		source.reset()
		preview(t, repo, source, translation)
		if want := []string{"RJ00000013:zh-cn", "RJ00000010:ja-jp"}; !slices.Equal(source.statics, want) {
			t.Fatalf("requests = %v, want %v", source.statics, want)
		}
	})
	t.Run("only the original is missing", func(t *testing.T) {
		repo, _ := catalog(t)
		source := newPreviewSource()
		source.staticErr["RJ00000010:ja-jp"] = offline
		if got := preview(t, repo, source, translation); got.Core.Circle != nil || got.Core.Title == nil {
			t.Fatalf("core = %+v", got.Core)
		}
	})
	t.Run("the title snapshot has no relation report", func(t *testing.T) {
		repo, _ := catalog(t)
		setTagLocale(t, repo, "ja-jp")
		source := newPreviewSource()
		source.bare = "RJ00000013:zh-cn"
		got := preview(t, repo, source, translation)
		if got.Core.Circle.Name != "circle RJ00000010:ja-jp" || got.Relation.ParentID == nil {
			t.Fatalf("circle = %s, relation = %+v", got.Core.Circle.Name, got.Relation)
		}
	})
	t.Run("an unsettled edition list is not kept", func(t *testing.T) {
		repo, _ := catalog(t)
		source := newPreviewSource()
		source.unsettled = true
		preview(t, repo, source, familyOriginal)
		if n := rowCount(t, repo, "source_preview_snapshots"); n != 0 {
			t.Fatalf("kept %d snapshots", n)
		}
	})
	t.Run("failed writes", func(t *testing.T) {
		repo, _ := catalog(t)
		setTagLocale(t, repo, "ja-jp")
		execSQL(t, repo, `CREATE TRIGGER refuse BEFORE INSERT ON source_preview_snapshots
			BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
		source := newPreviewSource()
		preview(t, repo, source, translation)
		if len(source.statics) != 3 {
			t.Fatalf("requests = %v", source.statics)
		}
	})
}

func fill(t *testing.T, repo *sqlite.Repository, cat *works.Service, source *previewSource, mode refresh.Mode) {
	t.Helper()
	result, err := refresh.NewService(cat, repo, source, source).Refresh(t.Context(), refresh.Request{
		WorkCodes: []string{string(translation)}, Mode: mode, Locale: "ja-jp",
	})
	if err != nil || len(result.Works[0].Issues) != 0 {
		t.Fatalf("refresh: %+v, %v", result, err)
	}
}

func TestFillMissingUsesPreviewSnapshots(t *testing.T) {
	live := []string{"RJ00000013:ja-jp", "RJ00000013:zh-cn", "RJ00000010:ja-jp"}
	for _, tc := range []struct {
		name    string
		mode    refresh.Mode
		change  string
		statics []string
	}{
		{"fill_missing", refresh.FillMissing, "", nil},
		{"refresh_all", refresh.RefreshAll, "", live},
		{
			"expired", refresh.FillMissing,
			`UPDATE source_preview_snapshots SET fetched_at = '2020-01-01T00:00:00.000000000Z'`, live,
		},
		{
			"old edition format", refresh.FillMissing,
			`UPDATE source_preview_snapshots SET snapshot_json = json_remove(snapshot_json, '$.format')`, live,
		},
		{"undecodable", refresh.FillMissing, `UPDATE source_preview_snapshots SET snapshot_json = '{'`, live},
		{"unreadable", refresh.FillMissing, `DROP TABLE source_preview_snapshots`, live},
		{
			"another tag language", refresh.FillMissing,
			`UPDATE source_preview_snapshots SET locale = 'zh-tw' WHERE locale = 'ja-jp' AND rj = 'RJ00000013'`,
			live[:1],
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, cat := catalog(t, string(translation))
			setTagLocale(t, repo, "ja-jp")
			source := newPreviewSource()
			preview(t, repo, source, translation)
			if tc.change != "" {
				execSQL(t, repo, tc.change)
			}
			kept := source.at
			source.reset()
			source.at = time.Now().UTC().Format(works.TimestampFormat)
			fill(t, repo, cat, source, tc.mode)
			if !slices.Equal(source.statics, tc.statics) {
				t.Fatalf("static requests = %v, want %v", source.statics, tc.statics)
			}
			detail, refusal := cat.Detail(translation)
			if refusal != nil || *detail.Title != "title RJ00000013:zh-cn" ||
				*detail.CircleName != "circle RJ00000010:ja-jp" || detail.SourceTags[0].Name != "tag ja-jp" {
				t.Fatalf("imported %+v, %v", detail, refusal)
			}
			states, err := repo.MetadataStates(t.Context(), []works.WorkCode{translation})
			if err != nil {
				t.Fatal(err)
			}
			at := func(group works.DataGroup) string {
				return time.Unix(0, states[translation][group].FetchedAt).UTC().Format(works.TimestampFormat)
			}
			if tc.statics == nil && (at(works.GroupCore) != kept || at(works.GroupEditions) != kept) {
				t.Errorf("core/editions fetched at %s/%s, want %s", at(works.GroupCore), at(works.GroupEditions), kept)
			}
			if at(works.GroupRelations) != source.at || at(works.GroupStatistics) != source.at {
				t.Errorf("relations/sales at %s/%s, want live", at(works.GroupRelations), at(works.GroupStatistics))
			}
		})
	}
}

func TestStoredRelationsAreNeverImported(t *testing.T) {
	repo, cat := catalog(t, string(translation))
	setTagLocale(t, repo, "ja-jp")
	source := newPreviewSource()
	preview(t, repo, source, translation)
	source.reset()
	source.at = time.Now().UTC().Format(works.TimestampFormat)
	source.noDynamic[translation] = true
	fill(t, repo, cat, source, refresh.FillMissing)
	// The work's static report is the fallback, so it is fetched; the original's circle is not imported.
	if want := []string{"RJ00000013:ja-jp", "RJ00000013:zh-cn"}; !slices.Equal(source.statics, want) {
		t.Fatalf("static requests = %v, want %v", source.statics, want)
	}
	var stale int
	if err := repo.DB().QueryRow(
		`SELECT COUNT(*) FROM relation_reports WHERE fetched_at <> ?`, source.at,
	).Scan(&stale); err != nil || stale != 0 || rowCount(t, repo, "relation_reports") != 2 {
		t.Fatalf("%d stored reports imported, %v", stale, err)
	}
}

func TestPreviewWriteDeletesExpiredSnapshots(t *testing.T) {
	repo, _ := catalog(t)
	execSQL(t, repo, `INSERT INTO source_preview_snapshots VALUES
		('RJ00000090','ja-jp','{}',?),('RJ00000091','ja-jp','{}',?)`,
		time.Now().UTC().Add(-7*24*time.Hour).Format(works.TimestampFormat),
		time.Now().UTC().Add(-7*24*time.Hour+time.Hour).Format(works.TimestampFormat))
	preview(t, repo, newPreviewSource(), familyOriginal)
	var left string
	if err := repo.DB().QueryRow(
		`SELECT group_concat(rj) FROM (SELECT DISTINCT rj FROM source_preview_snapshots ORDER BY rj)`,
	).Scan(&left); err != nil || left != "RJ00000010,RJ00000091" {
		t.Fatalf("left %s, %v", left, err)
	}
}

func TestSlowerPreviewKeepsTheNewerSnapshot(t *testing.T) {
	repo, _ := catalog(t)
	now := time.Now().UTC()
	save := func(title string, at time.Time) {
		t.Helper()
		if err := repo.SavePreviewSnapshot(t.Context(), translation, "ja-jp", refresh.Snapshot{
			Core: &works.ImportCore{Title: &title, FetchedAt: at.Format(works.TimestampFormat)},
		}, now.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		title, want string
		at          time.Time
	}{
		{"newer", "newer", now},
		{"older", "newer", now.Add(-time.Second)},
		{"same fetch, page check added", "same fetch, page check added", now},
	} {
		save(step.title, step.at)
		got, found, err := repo.PreviewSnapshot(t.Context(), translation, "ja-jp", now.Add(-time.Hour))
		if err != nil || !found || *got.Core.Title != step.want {
			t.Fatalf("after %q: %+v, %v, %v", step.title, got.Core, found, err)
		}
	}
}

// memoryStore keeps the time limit test free of database goroutines.
type memoryStore struct{ refresh.PreviewStore }

func (memoryStore) GetCommonSettings(string) (*workset.CommonSettings, error) { return nil, nil }

func (memoryStore) PreviewSnapshot(
	context.Context, works.WorkCode, string, time.Time,
) (refresh.Snapshot, bool, error) {
	return refresh.Snapshot{}, false, nil
}

func (memoryStore) SavePreviewSnapshot(
	context.Context, works.WorkCode, string, refresh.Snapshot, time.Time,
) error {
	return nil
}

func (memoryStore) PreviewRelations(
	ctx context.Context, in *works.ValidatedImport,
) (works.ResolvedRelation, []works.EditionSlot, error) {
	return works.ResolvedRelation{
		Role:            &in.Relations.Role,
		EditionLanguage: in.Relations.Language,
		OriginalID:      in.Relations.OriginalRJ,
	}, nil, ctx.Err()
}

// hangingSource never answers for one number.
type hangingSource struct {
	*previewSource

	id works.WorkCode
}

func (s hangingSource) FetchStatic(ctx context.Context, id works.WorkCode, locale string) (refresh.Snapshot, error) {
	if id == s.id {
		<-ctx.Done()
		return refresh.Snapshot{}, ctx.Err()
	}
	return s.previewSource.FetchStatic(ctx, id, locale)
}

func TestPreviewAnswersWithinFiveSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		run := func(hanging works.WorkCode) (refresh.Preview, error) {
			return refresh.NewPreviewer(memoryStore{}, hangingSource{newPreviewSource(), hanging}).
				Preview(t.Context(), translation)
		}
		if _, err := run(translation); !errors.Is(err, refresh.ErrSourceUnavailable) ||
			time.Since(start) > 5*time.Second {
			t.Fatalf("after %s: %v", time.Since(start), err)
		}
		start = time.Now()
		got, err := run(familyOriginal)
		if err != nil || got.Core.Circle != nil || time.Since(start) > 5*time.Second {
			t.Fatalf("after %s: %+v, %v", time.Since(start), got.Core, err)
		}
	})
}
