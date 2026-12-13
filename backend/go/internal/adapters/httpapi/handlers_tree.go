package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/fileops"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/works"
)

// dirResponse is one scanned work root of a library root: the observed
// facts plus the identity a page address carries.
type dirResponse struct {
	Name           string `json:"name"`
	Path           string `json:"path"`
	RelPath        string `json:"rel_path"`
	DirID          string `json:"dir_id"`
	AudioFileCount int    `json:"audio_file_count"`
	FileCount      int    `json:"file_count"`
	// AddedAt is when a scan first saw the directory.
	AddedAt time.Time `json:"added_at"`
	// WorkCode is the single work number the directory name carries, else null.
	WorkCode *string `json:"work_code"`
}

// dirListResponse is the GET /api/v1/libraries/{id}/dirs payload.
type dirListResponse struct {
	Dirs []dirResponse `json:"dirs"`
}

// memberTreeNodeResponse is one node of a member directory tree.
type memberTreeNodeResponse struct {
	Name     string                    `json:"name"`
	Path     string                    `json:"path"`
	RelPath  string                    `json:"rel_path"`
	Type     string                    `json:"type"               jsonschema:"enum=dir,enum=file"`
	Size     *int64                    `json:"size,omitempty"`
	Bitrate  *int32                    `json:"bitrate"`
	Format   string                    `json:"format"`
	Children []*memberTreeNodeResponse `json:"children,omitempty"`
}

func toMemberTreeNodeResponse(node *inventory.TreeNode) *memberTreeNodeResponse {
	if node == nil {
		return nil
	}
	var children []*memberTreeNodeResponse
	if node.Children != nil {
		children = make([]*memberTreeNodeResponse, len(node.Children))
		for i, child := range node.Children {
			children[i] = toMemberTreeNodeResponse(child)
		}
	}
	return &memberTreeNodeResponse{
		Name:     node.Name,
		Path:     node.Path,
		RelPath:  node.RelPath,
		Type:     node.Type,
		Size:     node.Size,
		Bitrate:  node.Bitrate,
		Format:   node.Format,
		Children: children,
	}
}

// listLibraryDirs returns every scanned work root of the library root,
// including empty ones and ones holding no audio. Recovery directories at every
// depth are not members and are left out.
func (s *Server) listLibraryDirs(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	dirs, err := s.deps.Library.Dirs(lib)
	if err != nil {
		writeInternal(w, err, "failed to list library folders")
		return
	}
	out := make([]dirResponse, 0, len(dirs))
	for _, d := range dirs {
		var code *string
		if r := works.CodesInDirName(d.Name); r.Kind == works.DirCodeSingle {
			c := string(r.Code)
			code = &c
		}
		out = append(out, dirResponse{
			Name:           d.Name,
			Path:           d.Path,
			RelPath:        d.RelPath,
			DirID:          d.DirID,
			AudioFileCount: d.AudioFileCount,
			FileCount:      d.FileCount,
			AddedAt:        d.AddedAt,
			WorkCode:       code,
		})
	}
	writeJSON(w, http.StatusOK, dirListResponse{Dirs: out})
}

// treeResponse is the stored tree of one member directory plus the identity it
// was addressed by, so a caller that only knows the identity learns which path
// it names (ADR 0003).
type treeResponse struct {
	Tree       *memberTreeNodeResponse `json:"tree"`
	DirID      string                  `json:"dir_id"`
	MemberPath string                  `json:"member_path"`
	// RJ is the work the member directory is bound to; null when unbound.
	RJ        *string `json:"rj"`
	Refreshed bool    `json:"refreshed,omitempty"`
}

// boundWork looks up the work a member is bound to. A failed lookup answers
// unbound: the tree is the point of the response, the binding only decorates it.
func (s *Server) boundWork(member *library.Member) *string {
	if s.deps.Works == nil {
		return nil
	}
	code, ok, err := s.deps.Works.WorkAt(member.Library.ID, member.RelPath)
	if err != nil || !ok {
		return nil
	}
	rj := string(code)
	return &rj
}

// getMemberTree returns the stored tree of one member directory, addressed by
// its directory id.
func (s *Server) getMemberTree(w http.ResponseWriter, r *http.Request) {
	member, ok := s.memberByDir(w, r)
	if !ok {
		return
	}
	tree, err := s.deps.Library.Tree(member)
	if err != nil {
		writeInternal(w, err, "failed to list folder entries")
		return
	}
	writeJSON(w, http.StatusOK, treeResponse{
		Tree:       toMemberTreeNodeResponse(tree),
		DirID:      member.DirID,
		MemberPath: member.RelPath,
		RJ:         s.boundWork(member),
	})
}

// refreshMemberTree re-scans one member directory and answers with the
// refreshed tree. Refreshing is a scan, so it takes the scanning side of the
// admission control: a running file operation refuses it instead of letting
// two writers touch the same tree (ADR 0001; ADR 0002).
func (s *Server) refreshMemberTree(w http.ResponseWriter, r *http.Request) {
	member, ok := s.memberByDir(w, r)
	if !ok {
		return
	}
	if s.deps.Inventory == nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "scan service not configured")
		return
	}
	release, admitErr := s.deps.Inventory.AdmitMemberRefresh(member.Library.RootPath)
	if admitErr != nil {
		writeScanAdmissionError(w, admitErr)
		return
	}
	if s.deps.AutoScan != nil {
		defer s.deps.AutoScan.Wake(member.Library.ID)
	}
	defer release()

	if err := s.deps.Inventory.RefreshMember(r.Context(), member.AbsPath, member.Library.RootPath); err != nil {
		// The refresh failed; the caller keeps the tree it already shows and
		// says so. Nothing else was touched, so the failure is the whole
		// outcome.
		status := http.StatusBadGateway
		code, message := "REFRESH_FAILED", "failed to refresh the folder"
		if scanErr, isScanErr := inventory.AsError(err); isScanErr {
			code, message = scanErr.Code, scanErr.Message
			if scanErr.Kind == inventory.ErrKindConflict {
				status = http.StatusConflict
			}
		}
		writeError(w, status, code, message)
		return
	}
	tree, err := s.deps.Library.Tree(member)
	if err != nil {
		writeInternal(w, err, "failed to list folder entries")
		return
	}
	writeJSON(w, http.StatusOK, treeResponse{
		Tree:       toMemberTreeNodeResponse(tree),
		DirID:      member.DirID,
		MemberPath: member.RelPath,
		RJ:         s.boundWork(member),
		Refreshed:  true,
	})
}

// memberByDir resolves the ?dir= parameter of a member-scoped request through
// the library entry, which owns the identity and the disk rules behind it, and
// answers the refusal itself.
func (s *Server) memberByDir(w http.ResponseWriter, r *http.Request) (*library.Member, bool) {
	lib, ok := s.library(w, r)
	if !ok {
		return nil, false
	}
	member, err := s.deps.Library.Member(lib, r.URL.Query().Get("dir"))
	if err != nil {
		writeResolveError(w, err)
		return nil, false
	}
	return member, true
}

// writeResolveError maps a refused member resolution to its response: the
// library's own codes first, then the member-path codes direct file management
// owns (a member that vanished, is a symlink, or is not a browsable folder).
func writeResolveError(w http.ResponseWriter, err error) {
	if libErr, ok := library.AsError(err); ok {
		switch libErr.Kind {
		case library.ErrKindInvalidArgument:
			writeError(w, http.StatusBadRequest, libErr.Code, libErr.Message)
		case library.ErrKindNotFound:
			writeError(w, http.StatusNotFound, libErr.Code, libErr.Message)
		case library.ErrKindConflict:
			writeError(w, http.StatusConflict, libErr.Code, libErr.Message)
		default:
			failed(w, err)
			writeError(w, http.StatusInternalServerError, libErr.Code, libErr.Message)
		}
		return
	}
	writeMemberError(w, err)
}

// writeMemberError maps a member resolution failure to its response.
func writeMemberError(w http.ResponseWriter, err error) {
	message := err.Error()
	switch {
	case strings.Contains(message, fileops.CodeMemberMissing):
		writeError(w, http.StatusNotFound, "MEMBER_MISSING", "the folder no longer exists")
	case strings.Contains(message, fileops.CodeSymlink):
		writeError(w, http.StatusBadRequest, "MEMBER_IS_SYMLINK", "symbolic links are not browsable")
	case strings.Contains(message, fileops.CodeMemberRoot):
		writeError(w, http.StatusBadRequest, "MEMBER_PATH_INVALID", "this path is not a browsable folder")
	default:
		writeError(w, http.StatusBadRequest, "MEMBER_PATH_INVALID", "this path is not a browsable folder")
	}
}

// busyMessage explains an admission refusal in the user's terms.
func busyMessage(err error) string {
	if busy, ok := errors.AsType[*admission.BusyError](err); ok {
		switch busy.Reason {
		case "a scan is running":
			return "a scan is running; wait for it to finish"
		case "direct file management is in progress":
			return "direct file management is in progress; wait for it to finish"
		case "another file operation is in progress":
			return "another file operation is in progress; wait for it to finish"
		default:
			return busy.Reason
		}
	}
	return err.Error()
}

func writeBusyError(w http.ResponseWriter, err error) {
	writeError(w, http.StatusConflict, "BUSY", busyMessage(err))
}
