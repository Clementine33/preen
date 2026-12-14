package scan

import (
	"context"

	"github.com/Clementine33/preen/backend/internal/inventory"
)

// Manual binds the scheduler's snapshot function once it has started.
func (s *Service) Manual(snapshot Snapshot) Manual {
	return func(ctx context.Context, target Target, full bool, stream Stream) error {
		req := inventory.Request{LibraryID: target.LibraryID, RootPath: target.RootPath, Full: full}
		admitted, err := s.run(ctx, req, func() (Batch, error) {
			if startErr := stream.Start(); startErr != nil {
				return Batch{}, startErr
			}
			var b Batch
			if snapshot != nil {
				b.Dirty, b.Finish = snapshot(target.LibraryID)
			}
			return b, nil
		}, stream)
		if !admitted {
			return err
		}
		return nil
	}
}

// Automatic reports admission separately so the scheduler can account for
// the synchronous idle hint from release, even if the window has since closed.
func (s *Service) Automatic(ctx context.Context, target Target, prepare Prepare) (admitted bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	req := inventory.Request{LibraryID: target.LibraryID, RootPath: target.RootPath, Automatic: true}
	return s.run(ctx, req, prepare, Stream{})
}

func (s *Service) run(ctx context.Context, req inventory.Request, prepare Prepare, stream Stream) (bool, error) {
	release, err := s.scanner.AdmitLibraryScan(req.RootPath)
	if err != nil {
		return false, err
	}

	result, err := func() (inventory.Result, error) {
		defer release()
		b, prepareErr := prepare()
		if prepareErr == nil && b.Check != nil {
			prepareErr = b.Check()
		}
		if prepareErr != nil {
			if b.Finish != nil {
				b.Finish(prepareErr)
			}
			return inventory.Result{}, prepareErr
		}
		req.DirtyDirectories, req.SelectedRoots, req.BeforeStat = b.Dirty, b.Selected, b.Check
		result, scanErr := s.scanner.Scan(ctx, req, stream.Progress)
		if b.Finish != nil {
			b.Finish(scanErr)
		}
		if stream.End != nil {
			stream.End(result, scanErr)
		}
		return result, scanErr
	}()
	// Manual scans retry the entire ledger. An automatic retry needs a new
	// enrollment so a routine scan cannot replace an idle user workset (ADR 0021).
	if err == nil && (!req.Automatic || result.IntakeEnrolled > 0) && s.dispatch != nil {
		s.dispatch(req.LibraryID)
	}
	return true, err
}
