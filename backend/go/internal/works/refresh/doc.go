// Package refresh owns source metadata refresh: group selection, source fallback,
// ancestor retrieval and imports through the work catalog's validation boundary.
// The resolved edition determines the title language and which original
// supplies the circle, independently of the language selected for tags.
// Parents named by the selected works' reports are fetched in batches up front;
// any other ancestor is fetched alone when its chain reaches it.
// After the works finish it checks in batches which of their Chinese edition
// pages DLsite has, without fetching those pages' data.
// Previewer answers Source Previews of numbers that need not be works: it uses
// the same retrieval rules, writes only Preview Snapshots, and a missing-only
// refresh may then use those snapshots instead of fetching static data again.
// It depends on works; the base catalog does not depend on this workflow.
// The refresh's only production entry is a workset execution, so Task, revision
// policy and batch execution live here together. The stored operation kind is
// still "metadata_refresh"; package placement does not change payloads or events.
// Planning freezes work targets; freshness and execution check only directory
// existence and basename, without scans or post-execution inventory checks.
// After the batch finishes, coverdelivery schedules one independent selected
// inventory refresh once this execution's cover demands are terminal.
package refresh
