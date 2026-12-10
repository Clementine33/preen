package intake

import (
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/works/refresh"
)

// step is one stage of an Automation Run: the Workset Operation it plans and
// executes, and the library switch that enables it. The fixed order of the
// list is the order of the run (ADR 0021); rename plugs in after metadata.
type step struct {
	kind string // operation type, also the step name stored in the ledger
	on   func(library.Intake) bool
}

var allSteps = []step{
	{kind: refresh.Kind, on: func(i library.Intake) bool { return i.MetadataRefresh }},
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
