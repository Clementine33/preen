package sqlite_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

const retryStamp = "2026-09-30T10:00:00.000000000Z"

// Synthetic old snapshots retain only Chinese entries, even for a subtitled
// original and a Japanese page issued after its Chinese original.
const historicalCatalog = `
INSERT INTO libraries(id, root_path, root_path_key) VALUES ('lib', ?1, ?1);
WITH old(id) AS (VALUES ('RJ01018467'),('RJ00305407'),('RJ01154500'),('RJ01638951'),('RJ01449056'))
INSERT INTO works(id,title,collected_at,updated_at) SELECT id,'old','` + testStamp + `','` + testStamp + `' FROM old;
INSERT INTO work_source_state SELECT id, g.column1, 'dlsite', updated_at
	FROM works CROSS JOIN (VALUES ('core'),('statistics'),('editions')) AS g;
INSERT INTO work_statistics SELECT id,1 FROM works;
INSERT INTO relation_reports(subject_rj,role,source,fetched_at)
	SELECT id,'original','dlsite',updated_at FROM works WHERE id <> 'RJ01449056';
INSERT INTO relation_reports VALUES
	('RJ01449055','parent','CHI_HANS','RJ01407907',NULL,'dlsite','` + testStamp + `'),
	('RJ01449056','child','CHI_HANS',NULL,'RJ01449055','dlsite','` + testStamp + `');
INSERT INTO work_translations(work_id,role,language,original_work_id,parent_work_id)
	SELECT id,role,r.language,CASE WHEN role='child' THEN 'RJ01407907' END,parent_rj
	FROM works JOIN relation_reports r ON subject_rj=id;
INSERT INTO work_language_editions(work_id,version_root_rj,language,display_order) VALUES
	('RJ01018467','RJ01018467','CHI_HANS',2), ('RJ00305407','RJ00305407','CHI_HANS',1),
	('RJ01154500','RJ01154500','CHI_HANT',1), ('RJ01638951','RJ01154500','CHI_HANT',1),
	('RJ01449056','RJ01449055','CHI_HANS',2);
INSERT INTO work_copies VALUES ('copy','RJ01018467','lib','RJ01018467 old','` + testStamp + `');
INSERT INTO work_user_data(work_id,rating,note) VALUES ('RJ01018467',9,'note');
INSERT INTO user_tags VALUES ('tag','saved');
INSERT INTO work_user_tags VALUES ('RJ01018467','tag');
INSERT INTO collections VALUES ('set','music','` + testStamp + `','` + testStamp + `');
INSERT INTO collection_works VALUES ('favorites','RJ01018467',0), ('set','RJ01018467',0);
INSERT INTO work_listening VALUES ('RJ01018467','main','track',12.5,1,3,NULL,'client',2,'` + testStamp + `');`

type historicalSource struct {
	at                               string
	staticDown, dynamicDown, invalid bool
}

func (s historicalSource) FetchStatic(_ context.Context, id works.WorkCode, locale string) (refresh.Snapshot, error) {
	if s.staticDown {
		return refresh.Snapshot{}, errors.New("static offline")
	}
	group := standaloneGroups()
	group.Relations.FetchedAt, group.Editions.FetchedAt = s.at, s.at
	group.Core = &works.ImportCore{
		Source:    "dlsite",
		FetchedAt: s.at,
		Title:     &locale,
		Circle:    &works.ImportCircle{Name: string(id)},
	}
	switch id {
	case "RJ00305407":
		group.Editions.Items = []works.ImportEditionItem{
			{VersionRootRJ: string(id), Language: "JPN", DisplayOrder: 1},
			{VersionRootRJ: "RJ00403014", Language: "CHI_HANS", DisplayOrder: 2},
		}
		group.Editions.Declarations = []works.EditionDeclaration{
			{VersionRootRJ: string(id), Language: "JPN,CHI_HANS", DisplayOrder: 1},
			{ImportEditionItem: group.Editions.Items[1]},
		}
	case "RJ01154500", "RJ01638951":
		group.Editions.Items = []works.ImportEditionItem{
			{VersionRootRJ: "RJ01154500", Language: "CHI_HANT", DisplayOrder: 1},
			{VersionRootRJ: "RJ01638951", Language: "JPN", DisplayOrder: 2},
		}
	case "RJ01449056", "RJ01449055", "RJ01407907":
		group.Editions.Items = nil
	case pageX:
		// Prove a recovered list alone can refine the old report.
		group.Relations = nil
	}
	return refresh.Snapshot{ImportRequest: group}, nil
}

func (s historicalSource) FetchDynamic(
	_ context.Context,
	ids []works.WorkCode,
	_ string,
) (map[works.WorkCode]works.ImportRequest, error) {
	if s.dynamicDown {
		return nil, errors.New("dynamic offline")
	}
	out := map[works.WorkCode]works.ImportRequest{}
	for _, id := range ids {
		r := &works.ImportRelations{Source: "dlsite", FetchedAt: s.at, Role: "original"}
		switch id {
		case "RJ01449056":
			r.Role, r.Language, r.ParentRJ = "child", new("CHI_HANS"), new("RJ01449055")
		case "RJ01449055":
			r.Role, r.Language, r.OriginalRJ = "parent", new("CHI_HANS"), new("RJ01407907")
		case pageX:
			if s.invalid {
				r.Role, r.Language, r.OriginalRJ = "parent", new("CHI_HANS"), new("RJ01449055")
			}
		}
		out[id] = works.ImportRequest{
			Relations:  r,
			Statistics: &works.ImportStatistics{FetchedAt: s.at, DLCount: new(17)},
		}
	}
	return out, nil
}

func (historicalSource) FetchASMR(context.Context, works.WorkCode, string) (refresh.Snapshot, error) {
	return refresh.Snapshot{}, errors.New("backup offline")
}

func (s historicalSource) run(
	t *testing.T,
	repo *sqlite.Repository,
	mode refresh.Mode,
	ids ...string,
) []refresh.WorkResult {
	t.Helper()
	svc := refresh.NewService(works.NewService(repo, nil, nil, nil, ""), repo, s, s)
	result, err := svc.Refresh(t.Context(), refresh.Request{Mode: mode, WorkCodes: ids})
	if err != nil || len(result.Works) != len(ids) {
		t.Fatalf("%s: %+v %v", mode, result, err)
	}
	return result.Works
}

func historicalDetail(t *testing.T, repo *sqlite.Repository, id works.WorkCode) *works.WorkDetail {
	t.Helper()
	d, ok, err := repo.GetWork(id)
	if err != nil || !ok {
		t.Fatalf("%s: found=%t err=%v", id, ok, err)
	}
	return d
}

func TestHistoricalEditionRefresh(t *testing.T) {
	for _, mode := range []string{"upgrade", "development"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "RJ01018467 old")
			if err := os.Mkdir(dir, 0755); err != nil {
				t.Fatal(err)
			}
			var repo *sqlite.Repository
			open := sqlite.NewRepository
			if mode == "upgrade" {
				repo = upgradeFrozenInitial(t, historicalCatalog, root)
			} else {
				open = sqlite.NewDevelopmentRepository
				dev, err := open(filepath.Join(t.TempDir(), "cache.db"))
				if err != nil {
					t.Fatal(err)
				}
				defer dev.Close()
				deletionSQL(t, dev, historicalCatalog, root)
				repo = dev
			}
			ids := []string{string(pageX), "RJ00305407", "RJ01154500", "RJ01638951", "RJ01449056"}
			assertHistoricalCatalog(t, repo, ids)
			var first map[works.WorkCode]*works.WorkDetail
			for _, step := range []struct {
				mode refresh.Mode
				at   string
			}{{refresh.RefreshAll, newer}, {refresh.RefreshAll, newest}, {refresh.RefreshDynamic, retryStamp}} {
				source := historicalSource{at: step.at}
				for _, item := range source.run(t, repo, step.mode, ids...) {
					if len(item.Issues) != 0 || len(item.Outcome.Warnings) != 0 || len(item.Outcome.Ignored) != 0 {
						t.Fatalf("%s: %+v", step.mode, item)
					}
				}
				first = checkHistoricalDetails(t, repo, ids, first)
			}
			path := databasePath(t, repo)
			if err := repo.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			checkHistoricalDetails(t, reopened, ids, first)
			assertStandalone(t, works.NewService(reopened, nil, nil, nil, ""), true)
			assertRepairedCatalog(t, first, root)
		})
	}
}

func assertHistoricalCatalog(t *testing.T, repo *sqlite.Repository, ids []string) {
	t.Helper()
	old := historicalDetail(t, repo, pageX)
	if *old.Title != "old" || len(old.Editions) != 1 || old.Editions[0].VersionRootRJ != pageX ||
		countRows(t, repo, "edition_evidence") != 0 {
		t.Fatalf("upgrade changed facts: %+v", old)
	}
	assertStandalone(t, works.NewService(repo, nil, nil, nil, ""), false)
	source := historicalSource{at: newer}
	for _, item := range source.run(t, repo, refresh.FillMissing, ids...) {
		if len(item.Outcome.Applied) != 0 || len(item.Issues) != 0 {
			t.Fatalf("lost freshness: %+v", item)
		}
	}
	chain := historicalDetail(t, repo, "RJ01449056")
	if *chain.Relation.ParentID != "RJ01449055" || *chain.Relation.OriginalID != "RJ01407907" ||
		treeRoots(chain) != "[RJ01407907 RJ01449055]" {
		t.Fatalf("lost legacy chain: %+v", chain)
	}
}

func checkHistoricalDetails(
	t *testing.T,
	repo *sqlite.Repository,
	ids []string,
	previous map[works.WorkCode]*works.WorkDetail,
) map[works.WorkCode]*works.WorkDetail {
	t.Helper()
	if countRows(t, repo, "works") != len(ids) {
		t.Fatal("created external works")
	}
	next := map[works.WorkCode]*works.WorkDetail{}
	for _, raw := range ids {
		id := works.WorkCode(raw)
		next[id] = historicalDetail(t, repo, id)
		if previous != nil && !reflect.DeepEqual(previous[id], next[id]) {
			t.Fatalf("unstable %s: %+v, previously %+v", id, next[id], previous[id])
		}
	}
	return next
}

func assertRepairedCatalog(t *testing.T, details map[works.WorkCode]*works.WorkDetail, root string) {
	t.Helper()
	page := details[pageX]
	if treeRoots(page) != "[RJ01018238 RJ01018467]" || page.EditionTree[0].Root.IsWork || *page.Title != "zh-cn" ||
		*page.CircleName != string(rootA) {
		t.Fatalf("page: %+v", page)
	}
	wantCopy := works.Copy{LibraryRoot: root, ID: "copy", LibraryID: "lib", RelPath: "RJ01018467 old"}
	if page.CollectedAt != testStamp || *page.Rating != 9 || page.Note != "note" || !page.Favorite ||
		len(page.CollectionIDs) != 1 || page.CollectionIDs[0] != "set" ||
		len(page.UserTags) != 1 || page.UserTags[0].Name != "saved" ||
		len(page.Listening) != 1 || *page.Listening[0].PositionSec != 12.5 ||
		len(page.Copies) != 1 || page.Copies[0] != wantCopy {
		t.Fatalf("lost personal data: %+v", page)
	}
	if info, err := os.Stat(filepath.Join(root, page.Copies[0].RelPath)); err != nil || !info.IsDir() {
		t.Fatalf("directory: %v %v", info, err)
	}
	multi, zh, ja, child := details["RJ00305407"], details["RJ01154500"], details["RJ01638951"], details["RJ01449056"]
	if *multi.Relation.Role != works.RoleOriginal || treeRoots(multi) != "[RJ00305407 RJ00403014]" ||
		*zh.Relation.Role != works.RoleOriginal || *zh.Relation.EditionLanguage != "CHI_HANT" || *ja.Relation.OriginalID != zh.ID ||
		treeRoots(zh) != "[RJ01638951 RJ01154500]" || treeRoots(ja) != treeRoots(zh) ||
		*child.Relation.ParentID != "RJ01449055" || *child.Relation.OriginalID != "RJ01407907" {
		t.Fatalf("repaired catalog: %+v %+v %+v %+v", multi, zh, ja, child)
	}
}

func TestHistoricalEditionRetry(t *testing.T) {
	repo := upgradeFrozenInitial(t, historicalCatalog, t.TempDir())
	cat := works.NewService(repo, nil, nil, nil, "")
	check := func(s historicalSource, issue string, core, dynamic string) {
		t.Helper()
		result := s.run(t, repo, refresh.RefreshAll, string(pageX))[0]
		if result.WorkCode != pageX || len(result.Issues) == 0 || result.Issues[0].Code != issue {
			t.Fatalf("retry result: %+v", result)
		}
		states, err := repo.MetadataStates(t.Context(), []works.WorkCode{pageX})
		if err != nil {
			t.Fatal(err)
		}
		for group, at := range map[works.DataGroup]string{
			works.GroupCore: core, works.GroupEditions: core, works.GroupRelations: dynamic, works.GroupStatistics: dynamic,
		} {
			if states[pageX][group].FetchedAt != mustTime(t, at).UnixNano() {
				t.Fatalf("%s: %+v", issue, states)
			}
		}
	}
	check(historicalSource{at: newer, invalid: true}, works.CodeRelationOriginalChain, testStamp, testStamp)
	d := historicalDetail(t, repo, pageX)
	if *d.Title != "old" || *d.DLCount != 1 || len(d.Editions) != 1 ||
		countRows(t, repo, "edition_evidence") != 0 {
		t.Fatalf("invalid submission survived: %+v", d)
	}
	check(historicalSource{at: newer, staticDown: true, dynamicDown: true}, "STATIC_FAILED", testStamp, testStamp)
	assertStandalone(t, cat, false)
	check(historicalSource{at: newer, staticDown: true}, "STATIC_FAILED", testStamp, newer)
	assertStandalone(t, cat, false)
	check(historicalSource{at: newest, dynamicDown: true}, "DYNAMIC_FAILED", newest, newer)
	assertStandalone(t, cat, true)
	check(historicalSource{at: retryStamp, staticDown: true}, "STATIC_FAILED", newest, retryStamp)
	assertStandalone(t, cat, true)
}
