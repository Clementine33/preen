// Package intake orchestrates the Automation Run of a library (ADR 0021).
// The library scan entry decides when to dispatch. A run replaces the library's single Workset with the
// Intake Ledger's unfinished copies, plans and executes each enabled step as
// an ordinary Workset Operation, and settles the ledger from the Unattended
// Verdicts. It only sequences Operations and reads verdicts; Task payloads stay
// opaque (ADR 0004).
//
// A library with no unfinished copy starts no run at all. A run is refused, never queued, when the library already has a run, when the
// current Workset is busy (the guard shares the replacement's transaction), when
// the user replaced the Workset meanwhile, or when the candidates exceed the
// Workset member limit. A run stopped by a replaced Workset, a failure or process
// shutdown sets the copies it did not judge back to pending; nothing resumes after a
// restart. The latest run per library is kept as a summary and no history.
//
// Steps are an ordered list (steps in step.go), so a further step plugs in as one
// more entry. A member stops at the first step that does not pass it; the later
// steps get it as an exclusion in their own draft, and a step starts executing
// only after the cover deliveries the run's earlier executions queued have ended
// (rename refuses admission while one is pending). Storage and the Workset service arrive as consumer-defined ports.
package intake
