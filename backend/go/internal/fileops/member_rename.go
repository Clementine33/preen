package fileops

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"

	"github.com/Clementine33/preen/backend/internal/librarypath"
)

// Codes a member rename refuses with, beside the shared path codes.
const (
	CodeNameReserved    = "NAME_RESERVED"
	CodeCoversPending   = "COVER_DELIVERY_PENDING"
	CodeStateSyncFailed = "RENAME_STATE_SYNC_FAILED"
	CodeRollbackFailed  = "RENAME_ROLLBACK_FAILED"
)

// RelocateDirectory moves every stored path identity of a directory and binds
// its copy to the work code, in one transaction: measured facts stay, so no
// media probe runs again.
type RelocateDirectory func(ctx context.Context, root, source, target, code string) error

// PendingCovers reports a cover delivery still writing under one of the paths.
type PendingCovers func(ctx context.Context, root string, paths []string) (bool, error)

// WithMemberRename wires the record move and the cover check RenameMember needs.
func (s *Service) WithMemberRename(relocate RelocateDirectory, pendingCovers PendingCovers) *Service {
	s.relocate, s.pendingCovers = relocate, pendingCovers
	return s
}

// MemberRenameRequest renames the member directory itself. Code is the one
// work code the caller read from Name (works imports this package, so the
// caller parses it); the copy is bound to it.
type MemberRenameRequest struct {
	LibraryRoot string
	MemberPath  string
	Name        string
	Code        string
}

// RenameMember renames a member directory in place and moves its records
// with it, without a rescan. The copy is bound to req.Code, so a different
// code rebinds it. A failed record move renames the disk back.
func (s *Service) RenameMember(ctx context.Context, req MemberRenameRequest) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if req.Code == "" {
		return "", errors.New("member rename needs the work code of the new name")
	}
	if s.gate == nil || s.renameFile == nil || s.withinRoot == nil || s.relocate == nil || s.pendingCovers == nil {
		return "", errors.New("member rename is not wired")
	}
	release, err := s.gate.BeginManual()
	if err != nil {
		return "", err
	}
	defer release()

	m, err := openMember(req.LibraryRoot, req.MemberPath, s.withinRoot)
	if err != nil {
		return "", err
	}
	name, err := targetName(m.root, req.Name)
	if err != nil {
		return "", err
	}
	if librarypath.IsReservedName(name) {
		return "", &PathError{CodeNameReserved, "the new name is reserved by the platform"}
	}
	parent := path.Dir(m.rel)
	targetRel := name
	if parent != "." {
		targetRel = parent + "/" + name
	}
	if targetRel == m.rel {
		return m.rel, nil
	}
	pending, err := s.pendingCovers(ctx, m.root, []string{m.abs})
	if err != nil {
		return "", err
	}
	if pending {
		return "", &PathError{CodeCoversPending, "a cover is still being delivered into this folder"}
	}
	target := librarypath.JoinRel(m.root, targetRel)
	nativeTarget := filepath.FromSlash(target)
	if err := s.renameFile(m.nativeAbs, nativeTarget); err != nil {
		return "", &PathError{errCode(err), err.Error()}
	}
	// The disk and the records must agree, so cancellation cannot stop here.
	if err := s.relocate(context.WithoutCancel(ctx), m.root, m.abs, target, req.Code); err != nil {
		if rollback := s.renameFile(nativeTarget, m.nativeAbs); rollback != nil {
			return "", &PathError{CodeRollbackFailed, fmt.Sprintf("%v; rollback: %v", err, rollback)}
		}
		return "", &PathError{CodeStateSyncFailed, err.Error()}
	}
	return targetRel, nil
}
