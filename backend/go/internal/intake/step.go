package intake

import (
	"github.com/Clementine33/preen/backend/internal/dirrename"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

// step is one stage of an Automation Run: the Workset Operation it plans and
// executes, and the library switch that enables it. The fixed order of the
// list is the order of the run (ADR 0021): metadata, then rename.
type step struct {
	kind string // operation type, also the step name stored in the ledger
	on   func(library.Intake) bool
	// exclude marks members excluded in the step's own draft document, for the
	// members an earlier step did not pass. The first step never has any, so it
	// declares none.
	exclude func(draft []byte, memberIDs []string) ([]byte, error)
}

var allSteps = []step{
	{kind: refresh.Kind, on: func(i library.Intake) bool { return i.MetadataRefresh }},
	{kind: dirrename.Kind, on: func(i library.Intake) bool { return i.Rename }, exclude: dirrename.ExcludeMembers},
}

func enabledSteps(i library.Intake) []step {
	var out []step
	for _, st := range allSteps {
		if st.on(i) {
			out = append(out, st)
		}
	}
	return out
}
