package refresh

import (
	"context"

	"github.com/Clementine33/preen/backend/internal/works"
)

// Catalog is the existing work catalog's read/write boundary.
type Catalog interface {
	Detail(works.WorkCode) (*works.WorkDetail, *works.Error)
	Import(works.WorkCode, works.ImportRequest) (works.ImportOutcome, *works.Error)
	ImportRelationReport(works.WorkCode, works.ImportRelations) (works.ImportOutcome, *works.Error)
}

// States reads group freshness and resolved parent links, including external
// reports, and keeps whether the source has each declared edition page.
type States interface {
	MetadataStates(context.Context, []works.WorkCode) (map[works.WorkCode]map[works.DataGroup]works.SourceState, error)
	RelationParent(context.Context, works.WorkCode) (*works.WorkCode, error)
	ChineseEditionPages(context.Context, []works.WorkCode) ([]works.WorkCode, error)
	SetEditionPagesListed(ctx context.Context, checked, listed []works.WorkCode) error
}

// Snapshot keeps a fetched main URL independent of whole-group validation.
type Snapshot struct {
	works.ImportRequest

	MainURL string
	// Rejected says why the source's report of a group was dropped, so an
	// unavailable group can name its cause.
	Rejected map[works.DataGroup]string
}

// DLsite exposes the two independent upstream channels. A number FetchDynamic
// leaves out of a successful answer has no page on DLsite.
type DLsite interface {
	FetchStatic(context.Context, works.WorkCode, string) (Snapshot, error)
	FetchDynamic(context.Context, []works.WorkCode, string) (map[works.WorkCode]works.ImportRequest, error)
}

// Backup supplies complete groups from the lower-priority source.
type Backup interface {
	FetchASMR(context.Context, works.WorkCode, string) (Snapshot, error)
}

// Service composes retrieval with the catalog's existing import rules.
type Service struct {
	catalog Catalog
	states  States
	dlsite  DLsite
	backup  Backup
}

// NewService creates a callable service; it starts no workers until Refresh is called.
func NewService(catalog Catalog, states States, dlsite DLsite, backup Backup) *Service {
	return &Service{catalog: catalog, states: states, dlsite: dlsite, backup: backup}
}
