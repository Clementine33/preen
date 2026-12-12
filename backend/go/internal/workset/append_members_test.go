package workset_test

import (
	"testing"

	"github.com/Clementine33/preen/backend/internal/workset"
)

// Appending keeps existing member ids, skips members already present, re-sorts
// by path and advances the metadata version; a stale version or a live session
// refuses it and leaves the members as they were.
func TestAppendMembersGrowsTheRecordInPathOrder(t *testing.T) {
	f := newFixture(t)
	f.standardLibrary("albumA", "albumB", "albumC", "albumD")
	workset.RegisterTasksForTest(f.svc, []workset.Task{
		stubTask{kind: workset.OperationTypeConversion, seed: `{"schema_version":1}`},
		stubTask{kind: "rename", seed: `{"schema_version":1}`},
	})
	first := f.createCurrent("追加", "albumB")
	sel := f.selection("lib-1", []string{"albumC", "albumB", "albumA"})

	res, err := f.svc.AppendMembers(f.ctx, first.WorksetID, workset.AppendMembersRequest{
		DirIDs: sel.DirIDs, IfMatchVersion: first.Version,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 2 || len(res.Skipped) != 1 || res.Skipped[0].Reason != workset.SkipDuplicate {
		t.Fatalf("added=%d skipped=%+v", res.Added, res.Skipped)
	}
	got := res.Workset.Members
	if len(got) != 3 || got[0].RelPath != "albumA" || got[1].RelPath != "albumB" || got[2].RelPath != "albumC" ||
		got[1].MemberID != first.Members[0].MemberID || res.Workset.Version != first.Version+1 {
		t.Fatalf("members = %+v version=%d", got, res.Workset.Version)
	}

	_, err = f.svc.AppendMembers(f.ctx, first.WorksetID, workset.AppendMembersRequest{
		DirIDs: f.selection("lib-1", []string{"albumD"}).DirIDs, IfMatchVersion: first.Version,
	})
	if werr, ok := workset.AsError(err); !ok || werr.Code != "VERSION_CONFLICT" {
		t.Fatalf("stale version: %v", err)
	}
}

func TestAppendMembersRefusesABusyRecord(t *testing.T) {
	f := newFixture(t)
	f.standardLibrary("albumA", "albumB")
	workset.RegisterTasksForTest(f.svc, []workset.Task{
		stubTask{kind: workset.OperationTypeConversion, seed: `{"schema_version":1}`},
		stubTask{kind: "rename", seed: `{"schema_version":1}`},
	})
	first := f.createCurrent("占用", "albumA")
	if _, err := f.svc.StartGeneration(f.ctx, first.WorksetID, "rename", workset.StartGenerationRequest{
		IfMatchVersion: 1, IdempotencyKey: "busy-append",
	}); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.AppendMembers(f.ctx, first.WorksetID, workset.AppendMembersRequest{
		DirIDs: f.selection("lib-1", []string{"albumB"}).DirIDs, IfMatchVersion: first.Version,
	})
	if werr, ok := workset.AsError(err); !ok || werr.Code != "RECORD_BUSY" {
		t.Fatalf("want RECORD_BUSY, got %v", err)
	}
	after, _ := f.svc.GetWorkset(f.ctx, first.WorksetID)
	if len(after.Members) != 1 || after.Version != first.Version {
		t.Fatalf("busy record changed: %+v", after)
	}
}
