package library

// Create registers a library for a root path. The root's canonical identity is
// the duplicate boundary (ErrLibraryExists); strict containment is ErrLibraryRootOverlap.
// Storage validates containment and writes the row in one transaction.
func (s *Service) Create(name, rootPath string) (*Library, error) {
	s.writes.Lock()
	defer s.writes.Unlock()
	lib, err := s.store.CreateLibrary(name, rootPath)
	if err == nil && s.OnChange != nil {
		s.OnChange(lib.ID, lib)
	}
	return lib, err
}
