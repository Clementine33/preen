package fileops_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Clementine33/preen/backend/internal/fileops"
)

type relocation struct{ source, target, code string }

func renameFixture(t *testing.T, relocateErr error) (*fixture, *[]relocation) {
	t.Helper()
	f := newFixture(t, false)
	moved := &[]relocation{}
	f.svc.WithMemberRename(func(_ context.Context, _, source, target, code string) error {
		*moved = append(*moved, relocation{source, target, code})
		return relocateErr
	}, func(context.Context, string, []string) (bool, error) { return false, nil })
	return f, moved
}

func TestRenameMemberMovesTheRecordsWithoutARescan(t *testing.T) {
	f, moved := renameFixture(t, nil)
	f.write("Works/RJ000001 old/01.flac", "audio")
	rel, err := f.svc.RenameMember(t.Context(), fileops.MemberRenameRequest{
		LibraryRoot: f.root, MemberPath: "Works/RJ000001 old", Name: "RJ000002 new", Code: "RJ000002",
	})
	if err != nil || rel != "Works/RJ000002 new" {
		t.Fatalf("rename: %q %v", rel, err)
	}
	if !f.exists("Works/RJ000002 new/01.flac") || f.exists("Works/RJ000001 old") {
		t.Fatal("the folder did not move on disk")
	}
	if len(*moved) != 1 || (*moved)[0].code != "RJ000002" || len(f.refreshed) != 0 {
		t.Fatalf("relocations=%+v refreshed=%v", *moved, f.refreshed)
	}
}

func TestRenameMemberRefusesWithoutTouchingTheDisk(t *testing.T) {
	f, moved := renameFixture(t, nil)
	f.mkdir("RJ000001 old")
	f.mkdir("RJ000001 taken")
	for name, code := range map[string]string{
		"RJ000001 taken": fileops.CodeTargetExists,
		"a/b":            fileops.CodeInvalidName,
		" padded":        fileops.CodeInvalidName,
		"CON":            fileops.CodeNameReserved,
	} {
		_, err := f.svc.RenameMember(t.Context(), fileops.MemberRenameRequest{
			LibraryRoot: f.root, MemberPath: "RJ000001 old", Name: name, Code: "RJ000001",
		})
		if pathErr, ok := errors.AsType[*fileops.PathError](err); !ok || pathErr.Code != code {
			t.Errorf("%q: want %s, got %v", name, code, err)
		}
	}
	if !f.exists("RJ000001 old") || len(*moved) != 0 {
		t.Fatalf("a refused rename touched something: %+v", *moved)
	}
}

func TestRenameMemberRollsTheDiskBackWhenRecordsCannotMove(t *testing.T) {
	f, _ := renameFixture(t, errors.New("database is gone"))
	f.mkdir("RJ000001 old")
	_, err := f.svc.RenameMember(t.Context(), fileops.MemberRenameRequest{
		LibraryRoot: f.root, MemberPath: "RJ000001 old", Name: "RJ000001 new", Code: "RJ000001",
	})
	if pathErr, ok := errors.AsType[*fileops.PathError](err); !ok || pathErr.Code != fileops.CodeStateSyncFailed {
		t.Fatalf("want %s, got %v", fileops.CodeStateSyncFailed, err)
	}
	if !f.exists("RJ000001 old") || f.exists("RJ000001 new") {
		t.Fatal("the disk was not renamed back")
	}
}
