# Preen Backend HTTP / SSE API

The backend runs a single net/http API listener and owns the SQLite repository,
the scan service and the workset service. It defaults to loopback;
[server configuration](api/common.md#server-configuration) enables a fixed port
and authenticated LAN access.

HTTP endpoints live under `/api/v1`. Generated [wire schemas](api/schema/) describe JSON structure; [contract bindings](api/schema/contracts.json) map HTTP status codes and SSE event names to schemas. `task contract:check` rejects generated drift. Machine-checked contract coverage lives
in the Go tests (`backend/go/tests/e2e/*_test.go` and the
`backend/go/internal/adapters/httpapi` handler tests); this document is the human
reference.

## Contract documents

All endpoint documents use the shared authentication, error and path conventions.

| Document | Scope |
| --- | --- |
| [Common conventions](api/common.md) | Startup handshake, auth, CORS, error envelope, paths, health and shutdown |
| [Libraries, scans and file management](api/libraries.md) | Library CRUD, scan SSE, directories, member trees and direct file operations |
| [Intake Ledger](api/intake.md) | Per-library intake counts, paged attention list and ignoring |
| [Processing records and operations](api/worksets.md) | Current records, scope, versions, drafts, generation and operation routes |
| [Rename and metadata refresh tasks](api/tasks.md) | Task payloads, rename proposals, metadata refresh and asynchronous copy covers |
| [Operation execution](api/executions.md) | Execution guards, scope, results, SSE, cancellation and inventory sync |
| [Audio conversion](api/conversion.md) | Sparse conversion drafts, common settings, frozen revisions and conformance rules |
| [Classifier tags](api/policies.md) | Conversion classifier tag vocabulary |
| [User preferences](api/preferences.md) | Server-synced Format Preference and Default Library |
| [Outbound Proxy](api/outbound-proxy.md) | Deployment-wide outbound proxy for metadata sources, cover downloads and the update check |
| [Update Check](api/update-check.md) | The server's one startup check for a newer stable release |
| [Work catalog](api/works.md) | Works, source previews, personal data, tags, content manifests, thumbnails, media facts, metadata imports and listing filters |
| [Work collections](api/collections.md) | Ordered collections, built-in Favorites, incremental membership edits and deletion protection |
| [Diagnostics](api/diagnostics.md) | Diagnostic Log output, `PREEN_LOG_LEVEL`, access log and Log Export |
| [Database record cleanup](api/maintenance.md) | Selected history, work, relation report and source categories, preview, process-owned runs, polling, cancellation and admission |
