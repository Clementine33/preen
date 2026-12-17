# Libraries, scans and file management

[API reference](../api.md) · [JSON schemas and endpoint/event bindings](schema/contracts.json) · [Common conventions](common.md)

## Endpoints

| Method | Path | Auth | Status | Schema / Response |
| --- | --- | --- | --- | --- |
| GET | `/api/v1/libraries` | yes | 200 | [libraryListResponse](schema/libraryListResponse.json) |
| POST | `/api/v1/libraries` | yes | 201 | Req: [libraryCreateRequest](schema/libraryCreateRequest.json) · Res: [libraryResponse](schema/libraryResponse.json) |
| GET | `/api/v1/libraries/:id` | yes | 200 | [libraryResponse](schema/libraryResponse.json) |
| PATCH | `/api/v1/libraries/:id` | yes | 200 | Req: [libraryPatchRequest](schema/libraryPatchRequest.json) · Res: [libraryResponse](schema/libraryResponse.json) |
| DELETE | `/api/v1/libraries/:id` | yes | 204 | — |
| POST | `/api/v1/libraries/:id/scans` | yes | 200 | Req: [scanRequest](schema/scanRequest.json) · SSE stream ([scanEventData](schema/scanEventData.json)) |
| GET | `/api/v1/libraries/:id/dirs` | yes | 200 | [dirListResponse](schema/dirListResponse.json) |
| GET | `/api/v1/libraries/:id/tree?dir=…` | yes | 200 | [treeResponse](schema/treeResponse.json) |
| POST | `/api/v1/libraries/:id/tree/refresh?dir=…` | yes | 200 | [treeResponse](schema/treeResponse.json) (`refreshed: true`) |
| POST | `/api/v1/libraries/:id/tree/rename?dir=…` | yes | 200 | Req: [folderRenameRequest](schema/folderRenameRequest.json) · Res: [folderRenameResponse](schema/folderRenameResponse.json) |
| POST | `/api/v1/libraries/:id/file-operations` | yes | 200 | Req: [fileOperationRequest](schema/fileOperationRequest.json) · Res: [fileOperationResponse](schema/fileOperationResponse.json) |
| GET | `/api/v1/libraries/:id/operations/:type/current` | yes | 200 | [currentRecordResponse](schema/currentRecordResponse.json) |
| PUT | `/api/v1/libraries/:id/operations/:type/current` | yes | 201/200 | [recordCreateResponse](schema/recordCreateResponse.json) (see [Processing records](worksets.md#creating-the-current-record)) |

## Library object

Schema: [libraryResponse](schema/libraryResponse.json). `POST /api/v1/libraries`
requires `root_path` to exist as a directory on the machine the backend runs on,
otherwise 400 `LIBRARY_ROOT_INVALID`. Overlap and duplicate checks below stay
lexical. The web client shows the root read-only once the library exists.
New libraries default to `storage_class: "hdd"`, `remote: false` and
`auto_scan: false`; the creation body carries none of them. `PATCH` applies only
the fields present (`name`, `storage_class`, `remote`, `auto_scan`, the intake
switches in [libraryPatchRequest](schema/libraryPatchRequest.json)); any other
`storage_class` value (including `""` and `null`) returns
400 `INVALID_STORAGE_CLASS`, and a `remote` or `auto_scan` that is not a JSON
boolean (including `null`, numbers and strings) returns 400 `INVALID_ARGUMENT`.
An explicit `false` applies. An omitted value preserves the current setting,
including when edits to different fields overlap: one `PATCH` reads the row and
writes its changes in a single transaction, so concurrent requests never undo each
other's fields. Renaming a library preserves its settings; deleting it deletes
them with the library.

`remote` marks a Remote Library: one reached over the network, which Preen
never listens to for changes. An unmarked network mount lets the inventory
silently fall behind the disk. `auto_scan` enables Automatic Scans of the
library (ADR 0022). Every library object (list, detail, create and `PATCH`)
includes both settings and the required boolean `catch_up_pending` described
below.
Storage-class edits need no idle admission slot: started execution sessions and
media-facts batches keep their captured concurrency, and later work reads the
new value. Queued execution sessions capture it when the worker starts processing
them, before session preparation. Neither worker counts nor a second SSD library
list are file configuration.

### Intake switches

`intake_metadata_refresh` (识别) and `intake_rename` (重命名) are the library's
Intake automation switches (ADR 0021); both default to `false`, and there is no
conversion switch. `PATCH` accepts them as booleans next to `name` and
`storage_class`; an omitted switch keeps its value. They only store
configuration: this endpoint starts no run.

`intake_enabled_at` is `null` while both switches are off. When the first switch
turns on it records that moment; turning the second on later keeps the earlier
time, and turning both off clears it back to `null`. Internally it is stored in
the same fixed-width UTC form as `work_copies.created_at`
(`works.TimestampFormat`), so later SQL compares the two as text.

A request that turns a switch on (a switch going from `false` to `true`) is
refused with 409 `INTAKE_REQUIRES_SUCCESSFUL_SCAN` unless the library's most
recent scan completed (`last_scan_status` is `completed`, judged against the row the
request itself writes); a library that was
never scanned, or whose last scan failed or was cancelled, is refused. A refusal
changes nothing, including any `name` or `storage_class` in the same request.
Turning switches off is always allowed, and repeating a switch already on is not
an enable. The switches are columns of the library row, so deleting the library
deletes them.

Library roots must be disjoint: neither configured root may be a strict
ancestor of another. Creation returns 409
`LIBRARY_ROOT_OVERLAP` for containment in either direction. Canonical duplicates
keep 409 `LIBRARY_EXISTS`. Checks use the normal lexical root identity rules:
POSIX case is significant; drive and UNC paths compare without case; component
boundaries keep `/a`, `/a b` and `/ab` distinct. They do not traverse media or
resolve filesystem aliases.

A pre-existing overlapping configuration is left intact for repair. Names and
storage class remain editable; deleting a conflicting library unblocks
scanning. Media files are untouched.

The root is fixed at creation: member paths, the scanned inventory and copy
bindings are all relative to it, so `PATCH` carries no `root_path` (an unknown
field, 400). To use another directory, delete the library — its processing
record goes with it — and create it again at the new root. Deleting takes the
direct-file-management slot, so it does not interleave with file management
(ADR 0002).

`DELETE /api/v1/libraries/:id` removes the library **together with its
processing record**: the record, its members, operations, drafts, plans and
execution results become inaccessible in the same transaction, so no orphaned
record survives its library. Their stored payload is then removed in background
batches. The stored inventory, copy bindings and [Intake Ledger](intake.md) rows of the library root are removed
synchronously. Retirement cancels pending and running cover demands under the
cover publication guard, so a cover publishes before deletion commits or is
blocked at the final demand check. Media files, published covers
and all `Delete/` recovery directories on
disk are never touched. Deletion is blocked by active operation generation
(`GENERATION_IN_PROGRESS`) and by an active execution session
(`EXECUTION_IN_PROGRESS`).

## Automatic catch-up

`catch_up_pending` means the inventory may need a catch-up scan. This flag lives
in memory independently of `last_scan_*`. Enabled libraries start pending on
every process start and whenever `auto_scan` is turned on. Loading an HDD
configuration does no media checks or traversal. Turning off `auto_scan` or
successfully deleting the library cancels its automatic work and discards the
flag. Disabling automatic scanning leaves manual scans alone.

An explicit Member Files refresh (including opening that view), a file
operation returning item results, a successful member folder rename, or the end
of non-batch workset execution (including rename) provides one Wake
Opportunity for its library. Batch metadata refresh, a cached tree read,
admission refusal and preparation failure provide none. For an HDD or Remote Library that is still pending, Preen attempts one
ordinary whole-library scan after the operation releases its resources.
Local SSD libraries skip Wake Opportunities and use the hourly timer for
catch-up unless a change batch or manual scan covers it first. Directory reuse
and the in-place rewrite limits below apply. Automatic scans never request Full Rescan or open a scan
stream. Busy admission, active execution or planning, and `SCAN_IN_PROGRESS`
at admission or session creation skip the opportunity without queuing work,
changing `last_scan_*` or clearing the flag.

A successful Library Scan, including a manual Full Rescan, clears the flag.
Failure and cancellation leave it pending. For a Remote Library or a local library with a watch error,
regardless of storage class, the flag becomes true again one hour after the most recent
success in this process. Reads and Wake Opportunities compute it on demand,
with no timer, disk access or notification at expiry. Automatic scans record
their terminal status and then signal [works_changed](works.md), including
on failure and cancellation.

An enabled `ssd` library that is not `remote` gets an ordinary
whole-library scan every hour, even without known changes, counted from process
start, enablement or the edit that switched it into that combination; the
interval is fixed, not a setting. A busy tick leaves `catch_up_pending` unchanged
and waits for the next hourly tick without queuing a retry. A tick that arrives
clearly late (such as after system suspend) only schedules the next. An hourly
scan includes all known changed directories and closes their debounce window,
even if the window is still open or expires at the same time.
Switching `storage_class` or `remote` updates the hourly timer immediately.
Remote and `hdd` libraries have no periodic scans. Switching a local SSD to
HDD stops the listener and closes the change window while allowing a running
scan to finish. Marking a library remote also cancels automatic attempts in
progress. Both transitions retain dirty directories and set `catch_up_pending`.

Automatic scans request background media facts only for their own library.
Each admission, including retries after refusal or preemption, must occur
within ten minutes of the latest request for that library. Queue time and
system suspend count. Expiry leaves missing facts for a future request.
An admitted pass can continue, and global requests have no expiry.

### Local change signals

Enabled local libraries listen for changes: with inotify on Linux, and on
Windows with one recursive `ReadDirectoryChangesW` on the library root, which
covers new and moved-in directories without separate registration. Other
platforms report `watch_unavailable`. The Linux registration rules follow. Local
SSDs register at startup or enablement. HDDs register only after successful
catch-up or manual library scans. Linux follows a symbolic link at the configured root only.
Registration covers the root and directories
already in the inventory, without another tree walk. Creating or moving a
directory into the tree signals its parent. After a successful scan covering
that change, Preen registers newly inventoried directories, including existing
descendants of a moved tree. Removing or moving a subtree out of the library
withdraws its watches. A replacement at the same path gets new watches.

Registration is not atomic with scanning. Changes between observation and
registration can be missed. A missing directory or a directory timestamp
newer than the start of the scan sets `catch_up_pending`. Timestamp precision
can hide changes, and rewriting a file in place may leave directory timestamps
unchanged. Even an ordinary catch-up scan can miss that rewrite. Use a Full
Rescan to observe every file.

Creation, deletion, writes, metadata edits and both ends of a rename mark
their containing directories, including changes made by Preen. Reads alone
do not trigger scans. After 60 seconds of quiet, or ten minutes from the
first signal under continuous writes, Preen attempts one Automatic Scan. If
every changed directory lies inside a Work Root already in the inventory, that
scan covers only those Work Roots, each once, and leaves other works
untouched; it records `last_scan_*` like any scan. A change at the library
root or a Classification Directory (which may add or remove works), a
directory outside every known Work Root, ambiguous identity, an unreadable
Work Root list or a Work Root that has vanished makes the whole batch an
ordinary whole-library scan. A Work Root refused by member containment (such
as a symbolic link) fails the attempt instead. Pending catch-up joins the
batch and makes it whole-library. A failed or partially merged attempt keeps
every changed directory of the batch for the next opportunity. A busy attempt
can retry on an idle signal within the original ten minutes. After expiry the
library stays pending until another opportunity. Changes during a scan belong
to a new batch.

The optional `watch_error` is independent of scan results. Failure before the listener
first becomes ready preserves the last success and its one-hour deadline.
Losing coverage after readiness
sets `catch_up_pending` and retains known changed directories without starting
a scan. Remote and disabled libraries omit the reason.

| Value | Meaning |
| --- | --- |
| `watch_overflow` | The event queue overflowed (on Windows also an empty, enumerate-directory or malformed completion) or watch mappings became unreliable. The next successful whole-library scan rebuilds the listener. |
| `watch_limit` | Registration exhausted watch resources. This library cannot register again until restart, even after disabling and re-enabling automatic scans. |
| `watch_unavailable` | The platform, permissions, mount or other resources prevent listening. There is no background retry loop. |

A successful registration clears a recoverable reason. Missed events cannot
be reconstructed.

## Scan: POST + SSE

`POST /api/v1/libraries/:id/scans` takes a JSON object body; an empty body is
read like `{}`. The optional `mode` field accepts only `"full"`:
omitting it runs a Library Scan, which reuses eligible unchanged directories;
`{"mode":"full"}` runs a Full Rescan, reading every directory without reuse.
Every other supplied value, including `""`, `null` and non-string values,
returns 400 `INVALID_SCAN_MODE` before admission or SSE starts. Background
task-driven scans use the default Library Scan mode.

An optional `root_path` is retained for
client compatibility but must resolve to the selected library's configured
root; cross-library scan overrides are rejected with
`ROOT_PATH_OUTSIDE_LIBRARY`. The response is
`Content-Type: text/event-stream` with [scanEventData](schema/scanEventData.json)
payloads (see `sse.scan` in [contracts.json](schema/contracts.json)), and is
cancelled automatically if the client disconnects.

A successful scan always emits `started` then one or more `progress` then
`completed` (`scan_id` is set; `dirs_with_multiple_numbers`, `example_dirs`,
`examples_truncated`, and `unaddressable_names` appear when non-zero). Failures
end with `error` (`code`, `message`); client-initiated cancellation with
`cancelled`. The scan writes the library's
inventory — the only listing source: there is no separate derived folder table
to rebuild, and a rescan cannot renumber anything the workbench navigates by.
A `completed` scan state is recorded on the library. Once the response ended and
the scan's admission slot is released, a library with an intake switch on starts an
[Automation Run](intake.md#automation-run) in the background; a failed or canceled scan
starts none.

`files_scanned` includes both newly observed files and files carried forward
from reused directories; it is the reconciled file count, not a count of
filesystem metadata reads. Directories still count toward `dirs_scanned` when
their files are reused.

Ordinary manual and automatic scans re-observe files in signalled directories
even when directory mtime is unchanged. This can detect an in-place rewrite
when observed facts such as size or modification time change. Changes without
a signal may still be missed through reuse. Use Full Rescan to bypass reuse.
Client filesystem attribute caches can delay detection until a later scan.

`dirs_with_multiple_numbers` counts directories outside any work whose name
carries more than one work number; `example_dirs` lists some of them and
`examples_truncated` says the list is capped.

An entry whose name is not valid UTF-8 (raw bytes on Linux, an unpaired
surrogate on Windows) is an Unaddressable Name: it and its descendants are left
out of the inventory, never renamed, and not counted in scan progress. Rows a
previous scan stored for it are removed like any vanished entry. A full scan's
`completed` event reports `unaddressable_names`, their count. Each refused name
is logged at `warn` (`scan skipped unaddressable name`, see
[diagnostics](diagnostics.md#output)); read the full list from the Log Export.
Member refreshes and selected-folder scans skip such names without reporting
them. Rename the entry outside Preen and rescan.

Symbolic links below the library root, to files or directories, are left out of
the inventory by every scan and refresh: not followed, not counted and not
reported. The configured root itself may be a link. A link row stored by an
earlier version disappears when a scan next lists its directory; an unchanged
directory can be carried over without listing, so run one Full Rescan to remove
them all.

`Delete/` is a reserved recovery directory name at every depth. Such directories
and their descendants are skipped before reading their metadata or traversing
them, including old library-level recovery directories. They are not stored in
the inventory or counted in scan progress. A successful full rescan removes
recovery entries and copy bindings left by older scans. Windows paths compare
the name case-insensitively; POSIX paths compare it exactly.

Library Scans, Full Rescans, member refreshes and selected-folder scans reject an affected
pre-existing overlapping root with `LIBRARY_ROOT_OVERLAP`; unrelated sibling
libraries remain usable. The check applies to the configured library root,
not to the member or selected scope. HTTP scan and tree-refresh admission
return 409 JSON before starting SSE or traversal; refusal leaves inventory
unchanged. A conflict detected after a stream has started retains the same
code in its terminal `error` event. Internal task-driven scans apply the same
validation before traversing media.

A scan is refused with `EXECUTION_IN_PROGRESS` (409) while any record of the
library has a queued/running execution: an execution validates the inventory
the scan would rewrite. It is refused with `GENERATION_IN_PROGRESS` (409) while
the library has a queued/running planning, which refreshes the same inventory
itself, and with `SCAN_IN_PROGRESS` (409) while another scan of the library is
queued, running or merging. Other libraries' planning and scans do not matter.
Scan sessions of one root are exclusive however they start — Library Scan,
Full Rescan, member refresh, selected-folder scan — except that member
refreshes may run alongside each other: when two conflicting scans pass
admission together, the first to open its session runs and the other gets
`SCAN_IN_PROGRESS`. For a Library Scan that already answered 200 it arrives as
the terminal `error` event with that code. The refused scan never ran: it
leaves no failed session and does not change the library's last scan state.
It is also refused with `BUSY` (409) while direct file
management holds the admission slot, and it takes the scanning side of that
slot itself, so a file operation refuses a running scan in turn (ADR 0002).

## Directories and member trees

`GET /api/v1/libraries/:id/dirs` ([dirListResponse](schema/dirListResponse.json))
lists **every scanned work root** of the library, whether or not it holds audio,
with that directory's subtree counts. Recovery directories at every depth are
not members and are left out.

`added_at` is when a scan first saw the directory; rescans never move it.
`work_code` is the canonical work number (`RJ` + eight digits) when the
directory name carries exactly one, otherwise `null`.

`rel_path` is the data identity: it is stable across rescans, where a
scan-scoped folder id is not, and it is what a record's scope and file
management address. `dir_id` is the navigation identity a page address carries
instead of the name (ADR 0003): the backend derives it from a fixed version
marker, the library, the canonical identity of its root and the stored relative
path (SHA-256, first 128 bits, lowercase hex). The same root and path keep the
same value across rescans and restarts; renaming the directory, or changing the
library root, makes the old value unknown. It is an identity, **not** a
credential: the same auth and path checks apply to it as to any other route.

`GET /api/v1/libraries/:id/tree?dir=<dir_id>` ([treeResponse](schema/treeResponse.json))
returns the stored tree of one member directory, and answers with the identity
it resolved and the path that identity stands for, so a caller that only holds
the identity learns both. Each node carries its `rel_path` relative to the member
root (for file management; `""` on the root node). `rj` is the work number of
the Copy bound to that directory, or `null` when unbound.

The identity is resolved against the library's scanned inventory — the work
roots its listing shows, recovery directory excluded — and only the
single match is then checked on disk. The refusals are distinct:

| Condition | Answer |
|---|---|
| No `dir` parameter | 400 `DIR_ID_REQUIRED` |
| Not 32 lowercase hex characters | 400 `DIR_ID_INVALID` |
| No directory of this library has that identity | 404 `DIRECTORY_NOT_FOUND` |
| More than one directory claims it | 409 `DIRECTORY_AMBIGUOUS` (never the first match) |
| A work root in the inventory that is gone from disk | 404 `MEMBER_MISSING` |
| Names the recovery directory, or is a symlink | 400 `MEMBER_PATH_INVALID` / `MEMBER_IS_SYMLINK` |

The retired `?folder=<rel_path>` parameter is not read: a request that carries
it instead of `dir` is answered as a missing identity. A directory that no scan
has recorded yet has no identity to address.

`POST /api/v1/libraries/:id/tree/refresh?dir=<dir_id>` re-scans that one
member directory and returns [treeResponse](schema/treeResponse.json) with
`refreshed: true`; the refreshed directory keeps its own row in the inventory,
so it stays listed and stays addressable. It takes the
scanning side of the admission slot (see above) and answers `BUSY` (409) while
a file operation holds it. A refresh that meets an active Library Scan, Full
Rescan or selected-folder scan of the library root is `SCAN_IN_PROGRESS` (409);
other member refreshes do not block it. A failed refresh is `502` with the
scan's code: the caller keeps the tree it already shows and marks it unrefreshed.

## Renaming the member folder

`POST /api/v1/libraries/:id/tree/rename?dir=<dir_id>` ([folderRenameRequest](schema/folderRenameRequest.json)
→ [folderRenameResponse](schema/folderRenameResponse.json)) renames the member
directory itself in its parent. It takes the same direct-file-management slot
(`BUSY`, 409). `name` follows the rename rules of
[direct file management](#direct-file-management) (`INVALID_NAME`,
`NAME_TOO_LONG`), is refused when reserved (`NAME_RESERVED`), and must carry
exactly one work code (`NAME_CODE_INVALID`); nothing is sanitized. An existing
target is `TARGET_EXISTS` (409); a pending or running cover delivery into the
folder is `COVER_DELIVERY_PENDING` (409). The rename moves inventory paths,
conversion credentials, copy bindings and workset member paths in one
transaction, like an executed rename plan, and binds the copy to the name's
work code: a different code rebinds it, and an unbound folder becomes bound
(a missing work is created as a scan would). Media facts are kept. The
rename itself performs no rescan. After release, a pending HDD or Remote
Library can use this Wake Opportunity for catch-up. When the records cannot
move the disk is renamed back
(`RENAME_STATE_SYNC_FAILED`, 500; `RENAME_ROLLBACK_FAILED` when that also
fails). The answer names the new `dir_id` and `member_path`; the old `dir_id`
no longer resolves (ADR 0003). Rename plans frozen from the old path become
stale.

## Direct file management

`POST /api/v1/libraries/:id/file-operations` ([fileOperationRequest](schema/fileOperationRequest.json)
→ [fileOperationResponse](schema/fileOperationResponse.json)) is the second,
explicitly non-plan write path (ADR 0002). It holds the direct-file-management
slot for the whole request — including the inventory refresh that follows the
writes — and is refused with `BUSY` (409) while any scan is running or any
planning session or execution is queued or running.

| Operation | Items |
| --- | --- |
| `rename` | one item; `name` is a plain name, never a path (`INVALID_NAME`) of at most 255 units (`NAME_TOO_LONG`; UTF-8 bytes on Linux, UTF-16 code units on Windows, both on UNC) |
| `move` | one item; `target_dir` is an existing directory of the same member, or `"."` for the member root (`INVALID_TARGET_DIR`, `MOVE_INTO_SELF`) |
| `soft_delete` | one or more items, applied in order |

A refused request (nothing ran) answers `400` with the refusing code itself (`MEMBER_MISSING`, `PATH_INVALID`, `SYMLINK`, `OPERATION_DENIED`, …), and `REQUEST_REFUSED` only for other errors. A rename that changes only letter case of the same file is allowed on case-insensitive filesystems (ADR 0002).

Every path is validated independently of the request: absolute paths,
traversal, a path that leaves the member, a path through a symlink and a
symlink itself are refused (`PATH_INVALID`, `OUTSIDE_MEMBER`, `SYMLINK`), and
the member root is never an item. A destination that exists is refused
(`TARGET_EXISTS`) — a rename or move never overwrites, and the no-replace
rename of the target platform is what enforces it. A batch stops at its first
failure: the rest are reported as `not_attempted`, and nothing already done is
undone. Selecting a directory and something inside it is one operation: the
child is reported `skipped` with `COVERED_BY_PARENT`. A `soft_delete` whose recovery name or recovery directory name does not fit the same limit is reported `NAME_TOO_LONG` before anything is created.

A rename or move reports where the item landed as `target` (member-relative). A soft delete keeps
the work name and the item's member-relative path under
`<work parent>/Delete/<work name>/` and never overwrites media recycled earlier
(a collision becomes `<stem>.N<ext>`). For example, deleting
`分类/RJ000001/disc/track.flac` recovers it as
`分类/Delete/RJ000001/disc/track.flac`;
`recovered_path` is that location relative to the library root, for the user to restore from with their own
file manager. A refresh failure (`refresh.ok: false`, e.g. `REFRESH_FAILED`) is
reported beside the item results and never replaces them: the files were
modified, and both facts are stated.

Work roots may be nested beneath classification directories. The list exposes the
basename as `name` and the full library-relative path as `rel_path`; `dir_id`
keeps the existing identity algorithm. A work's internal RJ directories are not
separate list rows. Browsing, refresh and file operations resolve the same scanned
root and reject symbolic links along its entire ancestor chain, invalid paths,
escapes and any `Delete` subtree.

`completed.scan_id` still identifies this scan session. An entry's stored `scan_id`
is the last scan that actually wrote it; unchanged rescans leave `updated_at`
untouched. Staging records every observed entry for stale deletion. Changed size,
mtime or file/directory type invalidates media facts and advances the content
revision; other observed changes preserve facts and error status.
