package library

import "time"

// PatchRequest is a partial library edit: only the fields the caller sent
// (non-nil) change, so an explicit false applies.
type PatchRequest struct {
	Name            *string
	StorageClass    *StorageClass
	Remote          *bool
	AutoScan        *bool
	MetadataRefresh *bool
	Rename          *bool
}

// Patch applies a partial edit of the name, storage class, remote mark,
// automatic-scan switch and intake switches in one storage transaction, so
// concurrent edits of different fields never overwrite each other and a
// refused edit changes nothing. Turning an intake switch on is refused unless
// the last scan completed, judged against the row the transaction reads;
// turning one off is always allowed. The root is fixed at creation, so no path
// moves and no admission slot is needed.
func (s *Service) Patch(id string, req PatchRequest) (*Library, error) {
	if sc := req.StorageClass; sc != nil && *sc != StorageHDD && *sc != StorageSSD {
		return nil, ErrInvalidStorageClass
	}
	s.writes.Lock()
	defer s.writes.Unlock()
	lib, err := s.store.UpdateLibrary(id, func(lib *Library) error {
		before := lib.Intake
		if req.Name != nil {
			lib.Name = *req.Name
		}
		if req.StorageClass != nil {
			lib.StorageClass = *req.StorageClass
		}
		if req.Remote != nil {
			lib.Remote = *req.Remote
		}
		if req.AutoScan != nil {
			lib.AutoScan = *req.AutoScan
		}
		if req.MetadataRefresh != nil {
			lib.Intake.MetadataRefresh = *req.MetadataRefresh
		}
		if req.Rename != nil {
			lib.Intake.Rename = *req.Rename
		}
		in := lib.Intake
		if ((in.MetadataRefresh && !before.MetadataRefresh) || (in.Rename && !before.Rename)) &&
			lib.LastScanStatus != ScanCompleted {
			return ErrIntakeRequiresSuccessfulScan
		}
		switch {
		case !in.MetadataRefresh && !in.Rename:
			lib.Intake.EnabledAt = nil
		case lib.Intake.EnabledAt == nil:
			now := time.Now()
			lib.Intake.EnabledAt = &now
		}
		return nil
	})
	if err == nil && s.OnChange != nil {
		s.OnChange(id, lib)
	}
	return lib, err
}
