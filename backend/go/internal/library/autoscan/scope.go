package autoscan

import (
	"errors"
	"log/slog"
	"path"

	"github.com/Clementine33/preen/backend/internal/fileops"
	"github.com/Clementine33/preen/backend/internal/librarypath"
)

// Scope narrows a debounced change batch to the Work Roots it touched. Nil
// functions keep every attempt a whole-library scan.
type Scope struct {
	// WorkRoots lists the library-relative paths of the library's known Work Roots.
	WorkRoots func(root string) ([]string, error)
	// Resolve applies member containment to one library-relative directory.
	Resolve func(root, rel string) (string, error)
}

// selected maps changed directories to the Work Roots containing them. It
// returns nil for a whole-library scan: a change at the library root or a
// Classification Directory may add or remove works, and unknown or ambiguous
// identity cannot be narrowed safely. A root that fails containment for any
// reason other than having vanished is an error, never a silently smaller scope.
func (sc Scope) selected(check func() error, root string, dirs []string) ([]string, error) {
	if sc.WorkRoots == nil || sc.Resolve == nil || len(dirs) == 0 {
		return nil, nil
	}
	rels, err := sc.WorkRoots(root)
	if stopped := check(); stopped != nil {
		return nil, stopped
	}
	if err != nil {
		slog.Warn("automatic scan work roots unavailable", "root_path", root, "err", err)
		return nil, nil
	}
	key := func(rel string) string { return librarypath.RootPathKey(librarypath.JoinRel(root, rel)) }
	known := make(map[string]string, len(rels))
	for _, rel := range rels {
		clean, ok := librarypath.RelPath(rel)
		if !ok {
			return nil, nil
		}
		if prev, dup := known[key(clean)]; dup && prev != clean {
			return nil, nil
		}
		known[key(clean)] = clean
	}
	var picked []string
	seen := make(map[string]bool)
	for _, dir := range dirs {
		rel, ok := librarypath.RelPath(dir)
		if !ok {
			return nil, nil
		}
		work, found := "", false
		for cur := rel; cur != "." && !found; cur = path.Dir(cur) {
			work, found = known[key(cur)]
		}
		if !found {
			return nil, nil
		}
		if !seen[work] {
			seen[work] = true
			picked = append(picked, work)
		}
	}
	for _, rel := range picked {
		if err := check(); err != nil {
			return nil, err
		}
		if _, err := sc.Resolve(root, rel); err != nil {
			if e, ok := errors.AsType[*fileops.PathError](err); ok && e.Code == fileops.CodeMemberMissing {
				return nil, nil
			}
			return nil, err
		}
	}
	return picked, nil
}
