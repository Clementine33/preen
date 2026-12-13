package inventory

import (
	"path/filepath"
	"time"

	"github.com/Clementine33/preen/backend/internal/librarypath"
)

type directoryReuseStore interface {
	LoadDirectoryReuse(root string, margin time.Duration) (map[string]DirectoryReuse, error)
}

// directoryReuse never carries over a dirty directory; keys compare by
// librarypath.RootPathKey, so Windows drive and UNC paths ignore case.
func (s *Pipeline) directoryReuse(root string, full bool, dirty []string) (ReuseDirectory, error) {
	store, ok := s.repo.(directoryReuseStore)
	if full || !ok {
		return nil, nil
	}
	snapshot, err := store.LoadDirectoryReuse(root, 10*time.Second)
	if err != nil {
		return nil, err
	}
	dirtyKeys := make(map[string]struct{}, len(dirty))
	for _, rel := range dirty {
		dirtyKeys[librarypath.RootPathKey(librarypath.JoinRel(root, librarypath.NormalizeToPOSIX(rel)))] = struct{}{}
	}
	return func(path string, mtime int64) (DirectoryReuse, bool) {
		if len(dirtyKeys) > 0 {
			if _, isDirty := dirtyKeys[librarypath.RootPathKey(path)]; isDirty {
				return DirectoryReuse{}, false
			}
		}
		d, found := snapshot[filepath.ToSlash(path)]
		if !found || d.Mtime != mtime {
			return DirectoryReuse{}, false
		}
		return d, true
	}, nil
}
