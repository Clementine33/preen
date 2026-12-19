# Rename and metadata refresh tasks

[API reference](../api.md) · [JSON schemas and endpoint/event bindings](schema/contracts.json) · [Common conventions](common.md)

## Task settings

The common settings of a Task kind are deployment-wide (ADR 0008): one set per
kind, independent of any record, and this endpoint is the only way to read or
write it. `{type}` is `conversion`, `rename` or `metadata_refresh`; any other
value is 404 `UNKNOWN_OPERATION_TYPE`.

| Method | Path | Schema | Behavior |
| --- | --- | --- | --- |
| GET | `/api/v1/tasks/{type}/settings` | [taskSettingsResponse](schema/taskSettingsResponse.json) | Returns the stored set (or the Task's seed value while none was saved) with an `ETag` header; works in a library with no record. |
| PUT | `/api/v1/tasks/{type}/settings` | Req: [taskSettingsRequest](schema/taskSettingsRequest.json) · Res: [taskSettingsResponse](schema/taskSettingsResponse.json) | `If-Match` = last read `ETag` (`VERSION_REQUIRED` 400 without it, `VERSION_CONFLICT` 409 when stale). Returns 200 with the new set and `ETag`. |

`settings` is the task's common section ([conversion_CommonSettings](schema/conversion_CommonSettings.json),
[dirrename_Common](schema/dirrename_Common.json), or [refresh_Common](schema/refresh_Common.json)).
The `ETag` is the canonical-JSON hash of the stored object (a quoted string), so equal
stored settings have equal tags; when an older stored spelling is normalized on read,
`ETag` tracks the stored payload so the next `PUT` succeeds and writes the canonical
payload with its new `ETag`. An unreadable or invalid payload is 400
(`INVALID_SETTINGS`, or the task's own `INVALID_DRAFT`).

A save is all-or-nothing and runs in one transaction: it stores the set and
rewrites the common section of every editable record of the kind, each with its
draft hash and operation version, while member overrides, exclusions and
generated plans stay as they were (a rewritten record reads `needs_planning`).
Orphaned records never take part. `COMMON_SETTINGS_BUSY` (409) names a record
whose planning session or execution is queued/running; `COMMON_SETTINGS_UNREADABLE`
(409) names one whose stored draft cannot be read. Either refuses the whole
save. A record created afterwards starts from the stored set.

The draft PUT (`PUT /api/v1/worksets/{id}/operations/{type}/draft`) never
changes these settings: a common section that differs from the stored set is
refused with 409 `COMMON_SETTINGS_MISMATCH`. While no set was ever saved, the
reference is the record's own stored common section, so member-only edits keep
working.

## Rename task (schema version 1)

Use the operation routes with `{type}=rename`. Draft schemas:
[dirrename_Draft](schema/dirrename_Draft.json) /
[dirrename_Draft_request](schema/dirrename_Draft_request.json) (default template:
`[{rj}] {title}`, separator `、`).

A member record holds only an exclusion; any other member field is
`INVALID_DRAFT`, except a `name` left by drafts saved before per-folder names
were removed, which is dropped when read. To give one folder its own name,
rename it directly ([Renaming the member folder](libraries.md#renaming-the-member-folder)).
A plan frozen with a per-folder name (`custom_name`/`rebind_to`) is refused for
execution with `UNSUPPORTED_SCHEMA_VERSION`; plan again. Members without a record participate. The template and filters are
the deployment-wide [Task settings](#task-settings). Exactly one `{rj}` is required; the other allowed placeholders
are `{title}`, `{circle}`, `{voice_actors}`, `{language}`, `{release_date}`.
`{language}` is the work's current language code as listed in [works](works.md) (`JPN`, `NM`, `CHI_HANS`, …); a work with no known language is `METADATA_MISSING`.
`voice_actor_separator` (optional, omitted or empty means `、`) joins the actors
of `{voice_actors}` (sorted, deduplicated); it is at most 16 characters with no
control characters and none of `<>:"/\|?*`, else `INVALID_DRAFT`. No other
placeholder has more than one value, so none has a separator.
Unknown placeholders, unmatched braces, duplicate/unknown members and overrides
are `INVALID_DRAFT` (400); unknown versions are `UNSUPPORTED_SCHEMA_VERSION`
(400). Metadata text stays literal. Optional `title_filters` (omitted when
empty; `null` is `INVALID_DRAFT`) is an ordered list of up to 32 `{start, end}`
pairs that filter only `{title}`. Each `start` and `end` is at most 16 runes,
carries no control characters (`< 32`), and remains nonempty and non-whitespace
after removing Emoji variation selectors (`U+FE0E`, `U+FE0F`); surrounding
spaces around non-whitespace characters (e.g. `" - "`) and filename-reserved
characters are preserved. Duplicate rules comparing `(start, end)` without
`U+FE0E`/`U+FE0F` are deduplicated in order, keeping the first literal pair
(the 32-rule limit applies before deduplication). Rules run in list order: each
removes complete segments (including delimiters) using the nearest terminator
rather than nesting (`【a【b】` is removed in full) while leaving unclosed pairs
literal. Matching ignores `U+FE0E`/`U+FE0F` and consumes trailing variation
selectors immediately after a matched `end` (so `♥`/`♥️` and `☑`/`☑️` match
interchangeably without orphan selectors), while strictly distinguishing other
characters such as `~`, `～` and U+301C `〜`. If applying a rule would make the
remaining `{title}` empty or whitespace-only, that rule is skipped atomically;
otherwise, when at least one rule removed content, runs of Unicode whitespace
(including full-width spaces) collapse to a single ASCII space and ends are
trimmed (`Title 【特典】 Vol.2` becomes `Title Vol.2`). An originally empty
catalog `{title}` still blocks as `METADATA_MISSING`. Legacy drafts, stored
settings and frozen plans using `strip_bracketed_title`, `strip_tilde_title` or
`strip_book_title` (and legacy `member.name` fields) are compatibly decoded and
projected to `title_filters` on read in order `【…】`, `～…～`, `~…~`, `《…》`
ahead of any explicit entries, preserving `schema_version` 1 and old off-state
hashes; frozen plans affected by collapsed spaces or reordered tildes evaluate as
stale.

Each participating member produces one frozen component
([dirrename_Outcome](schema/dirrename_Outcome.json)) without modifying disk or
bindings. In [revisionResponse](schema/rename_v1_revisionResponse.json), the
classifier has empty tags and each `members[].task` is that member's single
frozen component, unchanged; excluded members and members without planning input
omit `task`. Each conclusion also carries a frozen `category`: `rename`,
`blocked` or `unchanged` (a `noop`: the folder already has its target name).
The rename plan page takes its tab counts
from `category_counts` and lists one category at a time through
`?category=…&limit=…` (all skipped folders, the first 200 of the others). Used metadata must be nonempty.
Illegal filename characters become `_`; outer whitespace and trailing dots/spaces
are removed. The result must still identify exactly the bound Work. A name
longer than 255 is blocked as `NAME_TOO_LONG`, without truncation or automatic
suffixes; the unit is UTF-8 bytes on Linux, UTF-16 code units on a Windows drive,
and both limits apply on a UNC path.

Batch rename does not follow a folder renamed by hand: a recorded folder that
is gone from its parent is `SOURCE_MISSING`. Renaming one folder by hand is the
file tree's [folder rename](libraries.md#renaming-the-member-folder), which moves
the folder's records itself. A plan frozen before this rule whose outcome still
carries `observed_name` is refused at execution with `UNSUPPORTED_SCHEMA_VERSION`;
plan again.

Block reasons: `METADATA_MISSING`, `WORK_UNBOUND`, `SOURCE_MISSING`,
`SOURCE_NOT_DIRECTORY`, `NAME_TOO_LONG`, `NAME_RESERVED`, `WORK_CODE_AMBIGUOUS`,
`TARGET_EXISTS`, `TARGET_COLLISION` (multiple proposals), `CASE_ONLY_RENAME`
(Windows roots). Planning uses the selected work paths directly and reads each
distinct parent once, without scanning classification directories or work
subtrees. Freshness compares the live naming proposal with the frozen proposal:
binding, template-used naming fields, source existence/name/type and target
occupancy. Directory mtime, media changes, sales, personal data, fetch timestamps
and unused fields do not stale plans. Existing plans use the same rules, ignoring
their old mtime-based fingerprints. Review always shows frozen names.

Execution uses the existing execution routes and per-component progress. Full
runs check the whole execution scope; selected runs check only selected roots;
empty runs access no directories. A blocked component never rejects
execution: it is skipped (the component result has `renamed:false` and
`skipped:<reason_code>`) and the other components run. To leave a folder out on
purpose, remove it from the batch. Pending cover deliveries under actual
rename roots refuse admission with `COVER_DELIVERY_PENDING` (409); wait or cancel
those deliveries first. Noops and terminal failed deliveries do not block.

Same-library generation and queued/running rename exclude each other, atomically
with session creation. Member refresh refuses queued/running rename in its
library, atomically with scan registration. Rename enqueue also refuses any
registered scan under the process-wide scan count (`BUSY`), including member
refreshes performed by generations in other libraries. Other-library queued
generation alone does not block. Execution performs no subtree scan or postcheck.

Each successful rename relocates inventory paths, conversion credentials, copy
bindings and all same-library workset member paths in one transaction. IDs and
media facts remain unchanged; frozen plans, requests and cover targets remain
historical. Other affected plans become stale. Existing recovery folders keep
their old names. Results and interrupted repair are described in
[Operation execution](executions.md).

## Metadata refresh task (schema version 1)

Use the operation routes with `{type}=metadata_refresh`. Audio files are not
required. Draft schemas: [refresh_Draft](schema/refresh_Draft.json) /
[refresh_Draft_request](schema/refresh_Draft_request.json) (default common:
`mode: "fill_missing"`, `locale: "zh-cn"`, `download_cover: false`).

Only `member_id` / `excluded` are stored per member; unknown fields and
duplicate/unknown members are rejected. Dynamic refresh normalizes
`download_cover` to false. The common section is written through the
deployment-wide [Task settings](#task-settings).

Planning freezes selected directories, copy/work targets and settings without
upstream requests or inventory scans. It checks each selected directory directly,
without scanning its contents or the classification directories. Each participating
member produces a frozen component ([refresh_Outcome](schema/refresh_Outcome.json)).
In [revisionResponse](schema/metadata_refresh_v1_revisionResponse.json), each
`members[].task` is that member's single frozen component with all fields
preserved; excluded members and members without planning input omit `task`. Each
conclusion's frozen `category` matches its `action` (`refresh`, `cover`, `skip`);
the metadata plan page reads only the revision's `category_counts`, never the
member list. Plan counts come from these conclusions: `refresh` runs; `cover`
and `skip` count as skipped metadata fetches. An unbound directory skips with `NO_WORK_BINDING`; in
`fill_missing` mode a work whose four data groups are all stored (in any tag
language) plans as `skip` with `ALREADY_COMPLETE`, or as `cover` when
`download_cover` is on: no fetch, only cover delivery;
a missing directory blocks with `SOURCE_MISSING`. Summary adds `work_count`
(distinct RJ); `operation_count` counts bound participating copies that are fetched. New plans
write `identity:""`; the same lightweight rule applies to existing plans and
their legacy identity fields are ignored. Freshness checks only the directory's
existence, real-directory type and frozen basename, using one Lstat. Binding,
physical identity, mtime, metadata and media/cover changes do not stale the plan.
Same-name directory replacements are allowed; rebinding does not change the
frozen RJ or cover target. Execution folder scope applies before deduplication
and cover enqueueing. Unbound skips are not re-resolved during execution.

StartExecution and the worker check the same actual execution scope; full runs
check all units, selected runs check only selected units, and empty worklists
access no directories. Global blocking, version, admission and one-session
rules still apply. Missing/renamed/non-directory inputs yield `INPUT_CHANGED`
(an admission `PLAN_NOT_EXECUTABLE` detail, or worker session failure). Permission
and I/O failures retain diagnostics as `SCAN_FAILED`; cancellation takes
precedence as `CANCELED`. No retries or scan fallback are performed. The batch
does not revalidate directories/inventory after importing metadata.

After the batch has stopped enqueueing covers and its execution is terminal,
an independent background refresh waits for this execution's cover demands to
be terminal (`succeeded`, `skipped`, `failed`, or `canceled`). It then collects
only target directories whose delivery reports `INVENTORY_REFRESH_FAILED`, for
both newly published and reused existing covers, and deduplicates them into one
scan. The scan uses bounded parallel folder walks (the built-in default of 32),
one staging writer and one selected-range merge. Inventory and bindings outside
that repair scope are preserved. An empty scope requests no file-operation
admission and creates no scan session. Batches without cover demands register no
follow-up. Download failures, publication failures and cancellations alone do not
trigger scans. A repair waits for file-operation admission, not unrelated cover
downloads. Scan failures are logged and do not change metadata or cover results;
there is no automatic scan retry. Pending repairs are process-local and do not
resume after backend restart. Actually published files can be discovered by a
later Library Scan because publication changes directory mtime, subject to
attribute-cache delay. Reusing an existing cover does not change directory mtime;
an unrepaired inventory failure on that path needs a successful cover retry,
member refresh or Full Rescan. Explicit cover retries do not schedule another
completion scan; they retain normal exact inventory updates.

Execution deduplicates upstream metadata by RJ and retains every selected copy
as a cover target. Per-work source failures continue; database failures or
cancellation stop the batch and preserve committed results. Each component and
SSE `component` event may contain optional `task_result`:
[refresh_WorkResult](schema/refresh_WorkResult.json) for refresh (selected by
`stage: "metadata"`), or the frozen skip payload ([refresh_Outcome](schema/refresh_Outcome.json),
`stage: "skipped"`). A partial failure yields session `failed` /
`METADATA_PARTIAL_FAILURE` after other works finish.

Metadata results and cover demands are persisted before metadata execution
ends. Covers run asynchronously and do not alter that session's terminal status.
Stopping metadata execution leaves previously queued demands intact; use the
separate cover cancel route to stop them. Metadata execution follows the usual
startup interruption rule; pending covers resume automatically.
Successful replacement of its plan or deletion of its processing record removes
that execution's pending demands. Failed planning preserves them. Shared
downloads continue while another demand for the same work needs them;
published cover files remain.

## Copy covers and asynchronous delivery

All routes below require the normal Bearer authentication.

| Method | Path | Schema | Behavior |
| --- | --- | --- | --- |
| GET | `/api/v1/works/{rj}/copies/{copyId}/cover` | — | Read the copy's existing local main image. Validates copy ownership; never starts a download. Actual image MIME, digest ETag, `private, no-cache` and `nosniff`; conditional GET and ranges use standard HTTP semantics. 404 `COPY_NOT_FOUND` / `COVER_UNAVAILABLE`, 409 `COVER_CONFLICT` / `INPUT_CHANGED`. |
| GET | `/api/v1/worksets/{id}/operations/{type}/executions/{executionId}/covers` | [coverReportResponse](schema/coverReportResponse.json) | Execution ownership is checked; `{type}` must be `metadata_refresh` (otherwise 404 `EXECUTION_NOT_FOUND`). |
| POST | same path + `/retry` | [coverReportResponse](schema/coverReportResponse.json) | Requeue every failed or canceled demand of the execution. Returns the updated report. Does not restart metadata execution. |
| POST | same path + `/cancel` | [coverReportResponse](schema/coverReportResponse.json) | Stop this execution's pending/running demands. A transfer still needed by another execution's demand for the same work continues. Returns the updated report. |

`running` marks a demand a worker has claimed; a restart returns it to
`pending`. Inventory failure reports `INVENTORY_REFRESH_FAILED` with `published`
retained.

Only main artwork is downloaded: the work's current stored cover URL, read when
the download starts, then ASMR.one `mainCoverUrl` on absence/rejection/download
failure.
Only HTTPS `img.dlsite.jp` is initially allowed, including every redirect and DNS
connection; unknown/nonpublic addresses yield `UNSUPPORTED_CDN`. No metadata
cookies or application token are sent. Per-request timeout 10 seconds, size cap
16 MiB, at most three attempts for network/5xx/429 with cancelable backoff.
Actual image signatures and decoding determine `webp`, `jpg`, `png`, `gif`;
HTML/damaged content is `INVALID_IMAGE`, excess bytes are `IMAGE_TOO_LARGE`.
Bytes are not transcoded. No conditional requests are sent.

Two workers each claim one pending demand together with every other pending
demand for the same work, download once into memory and publish to each copy.
Restart returns claimed demands to pending and downloads again; no bytes are
kept between attempts, and stopped demands remain stopped. Refresh-all always
downloads and leaves a file whose digest already matches untouched (`skipped`). Network transfers do
not hold directory admission. Publication waits for file-operation admission,
then checks the frozen directory exists with its frozen name and retains safe
path containment and symlink restrictions. It uses the frozen copy target without
comparing its current binding or physical identity and never creates a missing
directory. A moved/removed/non-directory path fails only its target; a same-name
directory replacement is accepted. The cover GET route still verifies current
copy ownership.

`fill_missing` skips exactly one valid supported `cover.*`; damaged files can be
replaced; multiple valid covers are `COVER_CONFLICT`. `refresh_all` publishes
`cover.{actual ext}` before removing old top-level supported `cover` names, never
other pictures. A durable publication journal completes extension cleanup on
retry after interruption. Normal publication checks write/Sync/Close, reuses the
downloaded bytes' digest and cleans old extensions without rereading the new
image. Recovery still confirms the journal digest before deleting old covers.
Partial cleanup reports the known published file and actual deletions. Observed
file facts and exact removed paths synchronize only those cover inventory rows,
preserving audio facts, bindings and unrelated rows without a member scan.
`INVENTORY_REFRESH_FAILED` retains `published` and does not roll back the file or
change metadata execution's terminal status. The journal remains until inventory
synchronization succeeds; retry can therefore remove stale inventory rows for
old files already deleted in a previous attempt.
No permanent central cover cache or scaled variants are created.

## Callable metadata refresh service

`metadata.Service.Refresh(ctx, Request)` accepts `WorkCodes`, `Mode`, `Locale`.
The entire request is validated before network activity; IDs are canonicalized,
deduplicated and sorted. Unknown works get per-work issues and are never fetched.
Defaults: `fill_missing`, `zh-cn`; alternatives: `refresh_dynamic`, `refresh_all`,
`ja-jp`, `zh-tw`. Results keep canonical ID order, with import outcomes and
source/group issues. One failed work does not abort other works.

Refresh groups edition declarations by canonical Work Number before choosing
one representative per JPN, CHI_HANS and CHI_HANT slot. Competing pages in a
slot favor the requested Work, then listed products of its type, then other
listed products, with source order as the tiebreaker. Failed lookups fall back
to source order and leave the preview uncached. Missing or malformed lists
and nonempty lists without a usable Work Number leave the stored group intact.
An explicit empty list clears it. Preview snapshots from before this selection
rule are cache misses.

DLsite can call a standalone edition an original without reporting a language,
original number, parent or children. A matching later entry for this Work and
a unique first entry for a different language in its own edition list can
identify the edition page and its original. Explicit translation links take
precedence. The static evidence survives a dynamic refresh. An accepted empty
edition list withdraws it. Neither this inference nor a page check imports
other products.

DLsite static supplies core/editions; dynamic supplies sales/relations. Static
relations may fill unavailable dynamic reports. ASMR.one supplies only missing
core/relations/editions. Its list can confirm the original's own first slot,
but cannot assign a different original. Sales always come from DLsite. Independently validated
complete groups go through the existing works import, preserving source priority,
timestamps, copies and personal data. Missing reports stay absent; explicit empty
edition/credit arrays remain empty. `Locale` / draft `locale` selects source tag
names only (UI: 标签语言). The title follows the edition slot (`CHI_HANS` →
`zh-cn`, `CHI_HANT` → `zh-tw`, JPN → `ja-jp`). A Chinese original can have a later
Japanese edition. A Japanese-only first product leaves the Chinese slot for
a later bilingual page without a recognized label. When both products
declare the same language set, explicit compatible edition labels can
distinguish them. Missing or conflicting
evidence cannot establish a direction. With no other edition, a Chinese-only
Work uses its own language and a Japanese/Chinese product keeps its Japanese
title. Core stores the chosen title language separately from the product
language used in filters. Edition pages and translations take their circle from the original’s
`ja-jp` snapshot. Accepted Core snapshots refresh source tag/circle display names
without changing entity IDs. Missing localized titles or original circles leave
Core unsubmitted and report issues; other complete groups still apply. When a
translation resolves to neither an original nor a parent, for instance because
several pages claim it, Core is submitted without a circle.

`fill_missing` first looks for data kept by a [source preview](works.md#source-preview)
of the same number and locale in the last 7 days. It uses it for `core` and
`editions`, including the localized title and the original's circle, instead of a
DLsite static request. The groups keep the preview's `fetched_at`. After
deletion and rescan, a matching snapshot can restore a missing list at the
same timestamp as the retained evidence. Older snapshots or conflicting
evidence at that timestamp require a fresh static request. Sales and
relations are never taken from a preview: when relations are wanted and the
dynamic report has none, the static data for `core` and `editions` is fetched
from DLsite, so that its relations are current. When only relations are missing,
no DLsite static request is sent and ASMR.one is asked, with or without a
preview. Edition pages are still checked by the refresh itself. `refresh_dynamic`
and `refresh_all` never use kept previews, and no refresh writes them.

Refresh follows only effective parent references upward, saving independent
relation reports for those canonical numbers. It does not follow OriginalRJ
alone, sibling IDs or language-edition lists. Ancestors receive no complete
Core, Statistics or Editions imports and no cover demands; the original page
may be read temporarily to obtain the selected Work's circle. Translation
reports cover `CHI_HANS` and `CHI_HANT`. The edition list also retains JPN.
An explicit JPN parent report is accepted only when the DLsite list confirms
the same Chinese original. External reports never create Works. Stored effective
parents drive traversal even when an incoming report is stale, lower priority,
unavailable or already present in missing-only mode. Each accepted report
commits atomically after its network request; failed retrieval retains existing
evidence, leaves missing evidence unknown and reports issues. Responses are
shared by Work/source/locale within one refresh; ancestor reports are deduplicated
and cycles terminate. Upstream failures are attached to the selected Work's
issues with the upstream ID; progress/results still describe only selected Works.
The parents named by the selected Works' applicable dynamic reports are requested
together, in the same batches as the Works, before any Work is imported; any
other ancestor is requested alone when traversal reaches it. Batching changes no
traversal rule. A failed batch is reported for each parent in it and those
parents are not requested from DLsite again in that refresh. ASMR.one is never
asked for an ancestor: it has no edition pages.

After all selected Works finish, every mode checks which of their stored
`CHI_HANS`/`CHI_HANT` edition pages DLsite has. Chinese originals are excluded.
The distinct numbers go through
the dynamic endpoint in the same batches; a number in the answer is listed, one
left out is unlisted, and the result applies to every stored edition list
naming it. This is only an existence check: no title, statistics, relation or
cover of those pages is imported. A failed batch keeps the previous results, is
logged and changes neither the refresh nor any Work's result. Works planning
skipped as complete are not checked, and cancellation skips the check.
Re-importing an edition list keeps the result for numbers it still names.
Unlisted pages are hidden from [`edition_tree`](works.md) only.

Static workers: 8; dynamic batches: 200 (DLsite answers HTTP 400 to more),
recursively split on HTTP 414. Shared client limits: DLsite 8 in flight / 10
starts per second; ASMR.one 2 in flight / 3 starts per second; default timeout
10 seconds; response limit 16 MiB; at most 3 attempts for network/5xx errors.
Both sources share these cooldown rules. HTTP 429 opens a throttle window of at
least 60 seconds, honoring longer `Retry-After`; requests wait it out and then
resume at the start interval, and the rate-limited request is resent at most
once. One request waits at most 10 minutes in total for throttle windows; a
longer remaining window fails it at once, naming the time left. HTTP 403 or
challenge headers (including a 429 with them) fail further source requests at
once for at least 60 seconds, honoring longer `Retry-After`, without shortening
an open throttle window. Five consecutive requests to one source that get no
HTTP response fail its requests the same way for 60 seconds; any HTTP response
resets the count, and one failure after the cooldown starts it again.
Cancellation stops new requests/imports. Neither scanning nor startup triggers
refresh automatically.

Shared [operation routes and versions](worksets.md) and [execution sessions](executions.md#execution-sessions) apply to these tasks. Metadata imports use the [work catalog contract](works.md#source-metadata-import).

Rename planning accepts nested scanned work roots and changes only their basename. Occupancy and batch conflicts are checked within each actual parent; equal targets in distinct parents are allowed. Plan freshness checks each participating parent. Rename execution follows [Rename component results and interrupted repair](executions.md#rename-component-results-and-interrupted-repair).

Conversion planning handles at most four work roots concurrently per session and preserves request order. Scan, planning and encoding limits are independent. Metadata planning also uses the saved library root and accepts copies beneath different classification directories.

### Repairing historical editions

For catalogs upgraded from v0.2.x, plan and execute a metadata refresh with
`mode: "refresh_all"` for the collected works, including both sides of each
suspected edition pair. Include all libraries if possible. Filtering by
Chinese would miss Japanese editions and works with unknown language.
`fill_missing` may skip a complete but outdated list. `refresh_dynamic`
does not fetch it, and a rescan only updates inventory.

Use each metadata component's `task_result.rj`, `issues` and `outcome` to
identify works to retry. Check for unavailable groups and failed DLsite
requests even if fallback data was available. Retry the affected numbers
with `refresh_all` when the source recovers. Other complete groups can be
accepted independently. An invalid relation structure rolls back the entire
submission for that work. Without reliable new evidence, the original
number lost from an old list may remain unknown.
