package library

import "time"

// IgnoreState names which ledger rows a bulk ignore removes.
type IgnoreState string

// The two states the Intake Ledger stores (ADR 0021): a finished or ignored
// copy has no row, so there is no done/ignored state.
const (
	IntakePending   IgnoreState = "pending"
	IntakeAttention IgnoreState = "attention"
)

// LedgerCounts are the library's unfinished intake copies by state.
type LedgerCounts struct {
	Pending   int
	Attention int
}

// LedgerEntry is one attention copy: where it lives, the step it stopped at and
// why. Step and ReasonCode are empty until a run has recorded them.
type LedgerEntry struct {
	CopyID     string
	WorkCode   string
	RelPath    string
	Step       string
	ReasonCode string
	UpdatedAt  time.Time
}

// LedgerView is the counts plus one page of attention rows, ordered by
// directory so consecutive pages neither repeat nor skip.
type LedgerView struct {
	Counts  LedgerCounts
	Entries []LedgerEntry
}

// LedgerStore is the Intake Ledger storage the use cases below call.
type LedgerStore interface {
	// IntakeLedger returns the counts and the attention rows from offset.
	IntakeLedger(libraryID string, limit, offset int) (LedgerView, error)
	// IgnoreIntakeCopy deletes one copy's row; a row that is already gone is no error.
	IgnoreIntakeCopy(libraryID, copyID string) error
	// IgnoreIntakeState deletes every row of one state and reports how many.
	IgnoreIntakeState(libraryID string, state IgnoreState) (int, error)
}

// IntakeLedger reads the library's ledger: counts and one attention page.
func (s *Service) IntakeLedger(id string, limit, offset int) (LedgerView, error) {
	if _, err := s.store.GetLibrary(id); err != nil {
		return LedgerView{}, err
	}
	return s.store.IntakeLedger(id, limit, offset)
}

// IgnoreIntakeCopy removes one copy from the ledger. Ignoring is idempotent: a
// copy that has no row (already ignored, finished or unbound) succeeds.
func (s *Service) IgnoreIntakeCopy(id, copyID string) error {
	if _, err := s.store.GetLibrary(id); err != nil {
		return err
	}
	return s.store.IgnoreIntakeCopy(id, copyID)
}

// IgnoreIntakeState removes every ledger row of one state and returns how many.
func (s *Service) IgnoreIntakeState(id string, state IgnoreState) (int, error) {
	if _, err := s.store.GetLibrary(id); err != nil {
		return 0, err
	}
	return s.store.IgnoreIntakeState(id, state)
}
