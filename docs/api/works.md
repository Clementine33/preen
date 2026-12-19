# Work catalog

[API reference](../api.md) · [JSON schemas and endpoint/event bindings](schema/contracts.json) · [Common conventions](common.md)

The catalog is the logical layer above the inventory: works identified by their
work number, the source metadata imported for them, the directories bound to
them, and the single user's data about them. The directory name is the only
authority on which work a directory holds, so there is no route that creates a
work or rebinds a copy — scanning does that (ADR 0009). Every work number in
a path or body is accepted in either case and in its 6- or 8-digit spelling, and
resolves to the canonical 8-digit form; `RJ123456` and `RJ00123456` are the same
work, while `RJ1657200` (7 digits) is refused.

| Method | Path | Schema | Contract |
| --- | --- | --- | --- |
| GET | `/api/v1/works` | [workListResponse](schema/workListResponse.json) | 200; one numbered page and `total` matching works. Filters and paging below. |
| GET | `/api/v1/works/random` | [randomWorkResponse](schema/randomWorkResponse.json) | 200; one random work of the current listing and its position (below). `WORK_NOT_FOUND` (404) when the filter lists nothing. |
| GET | `/api/v1/works/{rj}` | [workDetailResponse](schema/workDetailResponse.json) | 200; the work in full. Only scanning creates a Work; an external relation number without a Work returns `WORK_NOT_FOUND` (404). `collection_ids` names the user collections holding the work (below). |
| GET | `/api/v1/dlsite/{rj}` | [sourcePreviewResponse](schema/sourcePreviewResponse.json) | 200; DLsite's description of a number, collected or not. `SOURCE_WORK_NOT_FOUND` (404), `SOURCE_UNAVAILABLE` (503); never 429. See [Source preview](#source-preview). |
| GET | `/api/v1/inventory/media-facts/events` | `sse.media` in [contracts.json](schema/contracts.json) | Bearer-authenticated SSE (`changed`, `status`, `works_changed`, `intake_run`). See below. |
| GET | `/api/v1/works/{rj}/content` | [workContentResponse](schema/workContentResponse.json) | 200; the work's file manifest (ADR 0013): every bound copy's tree, below. |
| GET | `/api/v1/works/{rj}/content/{copyId}/{path...}` | — | 200; one manifest file's bytes (ADR 0013): `path` is the copy-root-relative manifest path. See below. |
| GET | `/api/v1/works/{rj}/thumbs/{copyId}/{path...}?h=240&v=…` | — | 200; one manifest image's thumbnail (ADR 0013). See below. |
| PUT | `/api/v1/works/{rj}/metadata` | Req: [workMetadataImportRequest](schema/workMetadataImportRequest.json) · Res: [importResponse](schema/importResponse.json) | 200; up to four independent data groups (below). |
| PATCH | `/api/v1/works/{rj}/user-data` | Req: [workUserDataPatchRequest](schema/workUserDataPatchRequest.json) · Res: [userDataResponse](schema/userDataResponse.json) | 200; only present fields are applied, and `"rating":null` clears it. |
| PUT | `/api/v1/works/{rj}/listening` | Req: [workListeningRequest](schema/workListeningRequest.json) · Res: [listeningResponse](schema/listeningResponse.json) | 200 with the stored row. Upserts the work's row for that Rendition, except that a PUT whose `client` equals the stored row's and whose `seq` is not greater leaves the row (a different `client` always applies). `INVALID_ARGUMENT` (400) when `track_key` or `client` is empty, `position_sec < 0`, or not `0 <= track_index < track_count`. See below. |
| DELETE | `/api/v1/works/{rj}/listening` | — | 204; removes every Listening Position row of the work, Finished marks included. |
| PUT | `/api/v1/works/{rj}/user-tags` | Req: [workUserTagsRequest](schema/workUserTagsRequest.json) · Res: [userTagListResponse](schema/userTagListResponse.json) | 200; replaces the work's tag set with `tag_ids`. Unknown ids are `USER_TAG_NOT_FOUND` (404). |
| GET | `/api/v1/circles` | [circleFacetsResponse](schema/circleFacetsResponse.json) | 200; every circle a listed work carries, ordered by name. Takes the listing's filter parameters (below) and counts only listed works (a caller offering alternatives to its own pick leaves that dimension out). `sort`, `direction`, `limit`, `page` and any unknown parameter are `INVALID_ARGUMENT` (400). |
| GET | `/api/v1/voice-actors` | [voiceActorFacetsResponse](schema/voiceActorFacetsResponse.json) | 200; same shape and scoping for voice actors. Each `id` is what the listing's `circle` / `voice_actor` parameter takes. |
| GET | `/api/v1/tags` | [tagFacetsResponse](schema/tagFacetsResponse.json) | 200; same scoping for both tag vocabularies (`s:` refs for `source_tags`, `u:` refs for `user_tags`). A user tag no listed work carries is absent here; `GET /user-tags` is the whole vocabulary. |
| GET | `/api/v1/user-tags` | [userTagListResponse](schema/userTagListResponse.json) | 200; the full user tag vocabulary. |
| POST | `/api/v1/user-tags` | Req: [userTagRequest](schema/userTagRequest.json) · Res: [userTagResponse](schema/userTagResponse.json) | 200; **creates if new and returns existing otherwise** (idempotent by trimmed exact name). |
| PATCH | `/api/v1/user-tags/{id}` | Req: [userTagRequest](schema/userTagRequest.json) · Res: [userTagResponse](schema/userTagResponse.json) | 200; `USER_TAG_EXISTS` (409) on a name another tag holds. |
| DELETE | `/api/v1/user-tags/{id}` | — | 204; the tag's relations go with it, no work is touched. |
| DELETE | `/api/v1/works/{rj}` | — | 204; `WORK_NOT_FOUND` (404) for an absent Work; `WORK_IN_USE` (409) with `details[]` while stored Copies, a rating, a note, user tags or collection membership protect it (below). |

Ratings are integers 1–10 (`null` means unrated, which is not 0). Personal data
writes require an existing Work (`WORK_NOT_FOUND`, 404). User tag names are trimmed, must be non-empty, and
are unique as exact text — case is not folded and source tags are a separate
thing.

## Listening Position

A work's Listening Position is personal data beside rating and note
([CONTEXT.md](../../CONTEXT.md)): one snapshot row per (work, Rendition), where
`rendition` is the string the client derives for the track list's variant (`""`
for a single root Rendition). It is overwritten as listening moves on and is
not a log. Writing an unknown Work returns `WORK_NOT_FOUND` (404); losing
Copies keeps the rows. Listening Positions and Finished marks do not protect the
Work; permanent deletion removes them with it.

A row holds `track_key` (`variant/stem`), `position_sec`, `track_index` and
`track_count` (the track's 0-based place among the Rendition's tracks, a client
snapshot for display only), `finished_at` and `updated_at`. The server never
derives tracks: it stores what the client sends and locates by `track_key`. A
body with `"finished":true` sets `finished_at` to now and nulls `track_key`,
`position_sec`, `track_index` and `track_count`; a later position write
overwrites the position and keeps `finished_at`.

`client` is a random id a page makes once per load and `seq` the page's
counter, raised for every snapshot. They order one page's writes without
comparing clocks.

The detail answers `listening` ([listeningResponse](schema/listeningResponse.json)[]),
newest first, `[]` when none. Each listing item and collection member answers a
summary (`listening` in [workSummaryResponse](schema/workListResponse.json)) where
`state` is `finished` when any Rendition has `finished_at`, else `listening`
when any has a position, else `none`; `track_index`, `track_count` and
`updated_at` come from the most recently updated row with a position (`null`
when none).

The `favorite` flag is membership in the built-in
[Favorites collection](collections.md#favorites), shared by user-data writes,
work summaries, detail and the listing filter. Setting it appends the Work if
absent without moving existing favorites; clearing it removes membership.
Ratings and notes retain their existing behavior. Favorites and other collection
memberships now block permanent Work deletion with `WORK_IN_USE`; `details[]`
names each referencing collection. Removing a Copy or Library preserves membership.

## Permanent Work deletion

Deleting a Work removes database records only; media files are untouched. Any
stored Copy binding protects it, including one in an offline Library: deletion
never scans disk or treats inaccessible files as absent. A rating, a nonempty
note (including whitespace), user tags, or Favorites or other collection membership
also protects it. Listening Positions and Finished marks do not, and are deleted
with the Work. A user-data row with a null rating and empty note carries no data
and does not protect it; clearing both through `PATCH /works/{rj}/user-data` deletes
the row. First-collected time and source
metadata alone do not protect it. Relationship references do not protect catalog
membership: deleting a referenced Work keeps its independent relation report and
other Works' resolved original/parent numbers. Only records owned by the Work
are removed; deletion does not load or recompute the relation graph.

`WORK_IN_USE` retains the existing string-array `details[]` contract and includes
every actual reason: `a local copy is bound to this work`,
`a personal rating is saved for this work`, `a personal note is saved for this work`,
`user tags are attached to this work`, and
`a collection holds this work: <id> <name>` as applicable.

Eligibility and deletion run in one protected write transaction. Personal-data
patches, user-tag replacement, collection append, and Listening Position writes
check Work existence in their write transaction: if an edit commits first, its
data blocks deletion; if deletion commits first, the edit returns 404 /
`WORK_NOT_FOUND`. Clearing Listening Positions also checks existence and deletes
in one write transaction; repeating it for an existing Work succeeds, while a
deleted Work returns `WORK_NOT_FOUND`.

Successful deletion emits the existing `works_changed` notification after commit.
A refusal or rolled-back transaction emits none. The user-tag vocabulary and
classifier settings survive Work deletion.

## Work detail relationships

The detail route (not summaries) also answers `collection_ids`: the IDs of the
[user collections](collections.md) holding the Work, in the collection list's order
(creation timestamp, then ID), `[]` when none. Favorites is excluded; `favorite`
states it.

Each entry of the detail's `copies` carries `dir_id`, the navigation id of the
copy's folder (the `{dirId}` of the library's folder page; `""` if the library is
unknown).

After a source refresh, `language_editions` can contain JPN, CHI_HANS and
CHI_HANT. Each entry identifies the representative Work Number, label, display
order and source edition group ID. A product with several declared languages
occupies at most one slot. For instance, a Japanese product with Chinese
subtitles can have top-level `language` CHI_HANS and a JPN slot, leaving the
Chinese slots available to separately numbered editions. When the unique
first product declares only JPN, a later Japanese/Chinese product without a
recognized label takes its preferred Chinese slot. If both products declare
Japanese and Chinese, order alone cannot distinguish them. Source previews
use the same rules.

`title_language` records the locale selected for the stored title as `JPN`,
`CHI_HANS` or `CHI_HANT`. It can differ from `language` even when the tree is
empty. Use it for the title's HTML `lang` attribute. It is `null` when unknown,
including titles imported manually or stored before the upgrade. For an
original without a known slot or language in its relation, the web client
defaults an unmarked title to Japanese, as older refreshes did.

A separately numbered Chinese edition may be sold directly. Its resolved
`relation.role` is `parent`, with the original's number in `original_rj` and
`parent_rj` null. Its tree node is an `edition_page` and its `translations`
can be empty. For example, RJ01018467 occupies CHI_HANS and RJ01018238 occupies
JPN even when the latter has no catalog entry.

The detail also answers `edition_tree` (`editionSlotResponse` in
[workDetailResponse](schema/workDetailResponse.json)): the work's Language
Editions resolved into up to three slots in the order JPN, CHI_HANS, CHI_HANT,
or `[]` when the tree holds no node besides the work itself. The slot order
is independent of release order. A Chinese original can occupy CHI_HANS or
CHI_HANT, with a later Japanese `edition_page` in JPN. Other languages of
`language_editions` are not shown here. It combines the work's
`language_editions`, its resolved `relation`, and only children whose effective
resolved parent is that edition page. Raw child claims that lose to a
self-report or remain ambiguous are never tree edges. External reports
participate in resolution even when their subject is absent from the catalog, so
B → X → A retains X as B's parent and A as its original.

When a translation's list omits the original, the tree can recover the
original's slot from retained evidence or the original's own report and list.
An unresolved slot due to conflicting evidence stays unknown even when
viewed from a translation.

A Chinese original always stays. A Chinese edition page is left out when it
is an Unlisted Edition Page: a number
the edition list names but DLsite is confirmed to have no page for (see
[metadata refresh](tasks.md#callable-metadata-refresh-service)). A page never
checked counts as unknown and stays. An unlisted slot also stays when it is
held, or when its root is the detail Work or that Work's resolved parent. This
affects `edition_tree` only: `language_editions`, `relation_nodes`,
`relation_warnings` and the list filters still include the number.

`is_work` means a collected works row exists; `held` means
at least one Copy in any Library right now, online or not. A slot is held when its
root or any translation under its edition page is held. `translations` lists every definite resolved
translation of the page ordered by `rj`. The original's slot lists only the detail
Work, when its resolved parent is the original itself. That translation does not
make the original's slot held.

`relation_nodes` is the lightweight node set, sorted by canonical `rj`, with
one entry per number: the detail Work, every stored language-edition target,
every tree node, every node reached along the Work's effective parent chain,
and its resolved original number. It preserves external intermediate nodes
even when their language is unknown or outside the tree's three slots.
Unadopted raw child claims are not added to this set.

In `relation_nodes`, outer `role` is the resolved role (`original`, `parent`,
`child`) or `""` when unknown; `edition_tree` keeps its display roles
(`original`, `edition_page`, `translation`). Node `language` uses known Core
language, then resolved relation language, then the stored edition language.
Missing values stay `null`; a display slot alone does not establish a node’s declared
language. Use the root’s display role to identify the original.

`source_url` is constructed from the validated canonical RJ identity on the
supported DLsite source; legacy six-digit numbers use that source spelling.
Fetched URL text is never used for these navigation links. These lightweight
nodes carry no title, artwork, tags, statistics, personal data or copies.
`is_work=true` permits local detail navigation; an external number still returns
404 / `WORK_NOT_FOUND` from the full detail route. A retained report survives
Work deletion, and scanning the number again restores local presence and reuses
its relation facts. The retained evidence can identify the original and its
slot before the next refresh. It does not restore the full edition list, which
remains eligible for missing-only refresh.

`relation_warnings` is an array of `{code,rj,message}`, ordered by `rj` then
`code`, empty when none. It covers selected nodes and rejected direct child
claims of those nodes, without unrelated global conflicts. `RELATION_CONFLICT`
states that an accepted self-report won over a different declarer;
`RELATION_AMBIGUOUS` leaves the parent unknown when multiple declarers cannot be
resolved. Diagnostics do not create normal tree edges.

The complete detail is assembled in one deferred read-only SQLite snapshot:
metadata, relation, editions, diagnostics, node existence/held flags, copy
count/list, copy library roots (used for `dir_id`), and the stored local-cover
reference all describe one committed state. Concurrent imports, scans or
deletions may commit while it is read; a later request observes the newer state.

## Work content manifest

`GET /api/v1/works/{rj}/content` ([workContentResponse](schema/workContentResponse.json))
answers the work's files from the **stored inventory** — never a live walk —
as one tree per bound copy (ADR 0013). `tree` uses `rel_path` relative to the
copy root (`""` on the root node).

`dir_id` is the copy root's navigation identity (ADR 0003), resolved
server-side. A copy whose member directory no longer resolves on disk answers
`"online": false` with no `tree` — stale is worse than absent. A collected
work without Copies answers an empty `copies` array. `kind` classifies each file
(`aud`, `img`, `txt`, `lrc`, `vid`, `bin`); directories carry `children` (empty
included) and files carry no `children`, always carry `size`, and carry
`format` only for audio, as the container name the track list aggregates by.
`width`/`height`/`duration_sec`/`bitrate` are the inventory's facts (ADR 0013):
`null` means unmeasured, not zero. `bitrate` is in bits per second. Dimensions
and durations are measured in the background after a scan completes, so a
freshly scanned work can answer `null` for a while. `thumb_v` is an image's
opaque thumbnail version (`null` for every other kind), the `v` its thumbnail
address carries.

`GET /api/v1/works/{rj}/content/{copyId}/{path...}` serves one manifest
file's bytes. The route is read-only and takes no admission slot: only paths
the manifest holds are served, resolved inside the member under the same
containment checks [direct file management](libraries.md#direct-file-management) applies (out-of-bounds segments and
symlink traversal is refused; an unscanned file on disk is 404, not a guess).
Directories are refused, and the opened object must still be a regular file.

The `vid` kind is classified by extension (`.mp4`, `.m4v`, case-insensitive),
whatever format the inventory recorded; an audio-only `.mp4` is still `vid`.
It is served by the same content route (Range, `access_token`) and carries
`null` `format`, `bitrate` and `duration_sec`. Its `Content-Type` is the
sniffed `video/*` type, else `video/mp4`.

The `lrc` kind includes timed lyrics with `.lrc`, `.vtt` or `.srt` extensions
(case-insensitive). The detail page pairs these when the lyric filename without
its final extension equals the audio stem or a full filename of any audio format
present on the track (for example, `預約電話.mp3.vtt` matches `預約電話.mp3`).
Both naming styles have equal priority. If neither finds any candidate, the page
falls back to filenames with another audio extension (`.mp3`, `.wav`, `.flac`,
`.m4a`, `.aac`, `.ogg`, `.opus`), even when that audio format is absent; for example,
`1.m4a` can use `1.mp3.vtt`. Only this fallback ignores the audio extension's case.
Matching track stems and full audio filenames remain case-sensitive. In either matching stage,
the same variant directory (after format-marker normalization) takes precedence,
then `.vtt` is preferred over `.srt`, and `.srt` over `.lrc`, within each group. A manual pairing takes precedence. It reads
their bytes through the content route and follows the playing track's audio position. WebVTT and SRT cue end times
clear the highlight during gaps; clicking a line seeks only its matching track. Both formats are read
leniently: the `WEBVTT` header is not required, and either accepts `.` or `,` before the milliseconds.

- Besides the `Authorization` header, this route (and only this one) accepts
  the token as `?access_token=…`, so an `<img>` or `<audio>` element can load
  it by address. Only a completely absent Authorization header permits this
  fallback: malformed, empty or incorrect header credentials are refused.
- `ETag` keys on `(size, mtime, content_rev)`; `Cache-Control: no-cache`
  revalidates before reuse, so a rescan that changed the bytes changes the
  tag and a match answers 304. Original image addresses may carry optional
  `v=thumb_v` to reload a changed path; this does not change file cache semantics.
- `Accept-Ranges: bytes` with single-range 206 (`Range: bytes=0-99`). A
  multi-range request is answered with the whole file; an unsatisfiable range
  answers 416 with `Content-Range: bytes */<size>`.
- Images carry the type recognized from their bytes; unrecognized image
  bytes use `application/octet-stream`, regardless of extension. Audio can
  fall back to the container extension when byte sniffing is inconclusive.
  Text (`txt`/`lrc`) declares the character set the server
  sniffed (`UTF-8` → `Shift_JIS` → `GB18030` candidates) and the body is
  served exactly as stored — decoding happens once, at the client, per the
  header, using `arrayBuffer()` and `TextDecoder` (not `Response.text()`).
  A multibyte character cut off at the sample boundary is not an invalid
  encoding; truncated characters at actual EOF remain invalid.
  WebVTT files use `text/vtt`; other text uses `text/plain`.

`GET /api/v1/works/{rj}/thumbs/{copyId}/{path...}?h=…&v=…` serves one
manifest image scaled to a height (ADR 0013). The source goes through the
same copy binding, containment and whitelist as the file route; a non-image
path is `NOT_AN_IMAGE` (404). Read-only, no admission slot. Like the file
route it accepts the `access_token` query parameter, so an `<img>` can load it.

- `h` (required, positive) snaps up to a served height: 120, 240, 480 or 960.
  A source shorter than that is never upscaled.
- `v` is the image's `thumb_v` from the manifest, a digest of the file's size,
  mtime, `content_rev` and the engine version. Successful responses and their
  matching 304 at the current version have
  `Cache-Control: private, max-age=31536000, immutable`; any other
  `v` (or none) still answers, but `no-cache`, so a stale address never pins
  old bytes. `ETag` is `"<v>-<height>"`; a match answers 304.
- Opaque sources answer `image/jpeg`, sources with transparency `image/png`.
- `BUSY` (503) with `Retry-After` when the render queue is full — back off and
  retry. `IMAGE_TOO_LARGE` (422) over the pixel limit (about 100M pixels,
  checked from the header), `IMAGE_UNDECODABLE` (422) for bytes that do not
  decode; the page draws its hatched placeholder for both. Errors (including
  500) use `Cache-Control: no-store` and carry no successful-content ETag.
  Allowed cross-origin responses expose `Retry-After` to the client.

## Background media facts notifications

Each batch snapshots the storage class of its candidate libraries. Its probe
width is the most conservative candidate limit: HDD `min(8, C)`, SSD `min(16, C)`,
with `C = max(1, floor(logical CPU count × 2/3))`. Unowned inventory uses HDD.
Storage-class edits affect the next batch, and never resize one already probing.
Scanning and planning retain their existing scheduling.

`GET /api/v1/inventory/media-facts/events` is a bearer-authenticated SSE
connection (`sse.media` in [contracts.json](schema/contracts.json)); query-token
authentication is not accepted. It responds with `Content-Type: text/event-stream`
and `Cache-Control: no-cache`, emitting `event: changed` with `{}` after a
committed measurement batch (and once on connection); failed writes send none.
Each subscriber has only one pending `changed` notification, so slow clients coalesce
changes without blocking measurement. Every connection receives an initial
notification to cover changes while disconnected. A `: keep-alive` comment
is sent every 15 seconds; disconnection unregisters the subscriber. There are
no event IDs, replay history or persistent event fields.

The same connection also carries `event: status`
([mediaFactsStatus](schema/mediaFactsStatus.json)), the state of the Media Facts
Pass and what it has left, per library:

`state` is `running` while a pass holds the admission slot and measures,
`paused` while a kicked pass is refused or preempted and waits to retry (it
resumes by itself), and `idle` when no pass is in progress. Each library counts
its files whose media facts are still unknown, split at the pass cursor:
`pending` files come after it and will still be visited, `unmeasurable` files
were visited in this pass and stay unknown. A pass kicked while paused
starts over from the beginning when it resumes, and a kick pending when a pass
ends continues it without an `idle` in between. When idle, every remaining file is
`unmeasurable`. A library with both counts 0 is omitted, so `libraries` may be
empty.

One status is sent on every connection. A change of state is sent immediately;
within a state, one follows a committed batch with fresh counts, at most once
per second. Like `changed`, it coalesces: a slow subscriber keeps only the
latest status. The counts are computed on those occasions, not per file, so
they can trail the measured facts by up to a second.

The same connection also carries `event: works_changed` with `{}`: one is sent
on every connection, registered together with the subscription so no commit
between a reader's list and its connection is lost, and one follows each commit
that can change what the works pages show (metadata import, scan and inventory
merges, observed inventory such as a published cover, directory relocation, and
library removal or re-rooting). An Automatic Scan also signals after recording
its outcome and updating catch-up state, even on failure or cancellation.
A merge can signal earlier. Signals may coalesce or repeat, so clients cannot
count scans from them. The root application refreshes the library list (which
also supplies library detail), work lists, details, facets and manifests on
this signal, debounced by 1 second with a 5 second ceiling.

The stream emits `event: intake_run` with only `{"library_id":"..."}`
([intakeRunEvent](schema/intakeRunEvent.json)) after saving the initial
`running` summary of an [Automation Run](intake.md#automation-run), after
saving the replacement Workset's ID in that summary and after saving the
terminal summary, including `refused`. Other progress updates and writes that
save no summary emit nothing. Each subscriber coalesces pending signals per
library, so a fast run can produce one delivery. A slow reader never blocks
Intake or drops another library's signal. There is no initial `intake_run`
or replay. Clients read the latest run and current Workset on connection
and reconnection, then refresh the indicated library on each signal.

The root application maintains one connection, reconnecting after 1, 2, 4
seconds up to 30 seconds; 401 stops retries, and unmount cancels both the stream
and pending wait. Notifications cancel any older in-flight reads, refresh
active work-content and member-tree queries, and remove inactive caches.
Scanning and file/library mutations also refresh or remove work lists, details
and manifests. Rebinding a manifest preserves reading, lyric pairing and
playback. Thumbnail blobs are keyed by copy, path and `thumb_v`; changed
versions revoke the old blob and reload both thumbnail and original image.

## Source preview

`GET /api/v1/dlsite/{rj}` describes one DLsite number with the values a
[metadata refresh](tasks.md#callable-metadata-refresh-service) would import. The
number need not be a Work. DLsite is the only source; ASMR.one is not asked.

- `title` is never empty. `title_language` follows the same rules as in Work
  detail and identifies the language chosen for this preview. `source_tags`
  use the `locale` of the stored `metadata_refresh`
  [Task settings](tasks.md#task-settings), `zh-cn` when none is stored.
- `circle` of an edition comes from its original. It is `null` when the
  original's circle cannot be obtained; the rest is still answered.
- `language`, `release_date` and `cover_url` are `null` when unknown.
  `cover_url` is DLsite's address; no cover is downloaded.
- `voice_actors` and `source_tags` carry only `name`: they have no catalog ids.
- `relation` and `edition_tree` have the shapes and rules of
  [Work detail](#work-detail-relationships). They combine DLsite's report for this
  number with the relation reports the catalog already holds. An accepted
  report's explicit child list replaces the previous declarations for this
  preview, including when empty. Omitted children retain the catalog's
  declarations. If no usable new edition list is available, the preview uses
  the stored list. `is_work` and `held` are read from the catalog on every request.
- The tree's Chinese edition pages are checked with one request. Pages DLsite
  does not have are left out, by the same rules as in Work detail. If the check
  fails, they stay.

| Status | Code | When |
| --- | --- | --- |
| 400 | `INVALID_ARGUMENT` | `{rj}` is not a work number |
| 404 | `SOURCE_WORK_NOT_FOUND` | DLsite answers that it has no such number |
| 503 | `SOURCE_UNAVAILABLE` | DLsite cannot be reached, gives no usable answer in time, or is in a cooldown |

A request takes at most 5 seconds. Previews share DLsite's rate limits and
cooldowns with refreshes, but never wait for a cooldown to end: they answer 503 at
once. A 429 from DLsite is also answered as 503; this route never returns 429.

Preen keeps each static answer for 7 days from its fetch, per number and tag
language, together with the page check. A reusable preview sends no static
request and does not repeat a successful check. After deletion, a snapshot
that cannot restore the list against retained evidence is a cache miss.
A `fill_missing` refresh may use the kept answers too. A preview never creates a Work and never writes
metadata, relation reports or edition lists.

## Source metadata import

The target must already have a catalog entry; an absent target returns
`WORK_NOT_FOUND` (404). Accepted relations are independent reports keyed by their
canonical subject number. They retain role, language, original/parent numbers,
child declarations, source and fetch time even after that subject leaves the
catalog. Child declarations belong to their report; their target numbers do not
require catalog entries. Derived rows belong only to existing catalog Works,
and their original/parent numbers may refer to external subjects.

Report source and fetch time are the sole authority for relation freshness,
including an explicit report with no children. Metadata-state reads merge these
report states with catalog-owned core/statistics/editions states; deletion and
re-collection do not reset a retained report. Internal external-report import can
save an uncollected subject without creating a Work; it is not a new HTTP route.
An accepted change to either `relations` or `editions` saves evidence, validates
structure, updates affected catalog relations and creates warnings in one
transaction. Failure rolls it all back. The existing `works_changed`
notification follows successful commit.

A DLsite `original` report with no language, original, parent or children can
resolve to `parent` when its own DLsite list gives the subject a later slot
and another number the only `display_order: 1` in a different slot. The
entries must belong to the same group and have consistent languages and
ordering. An explicit translation link takes precedence. The original
report remains intact, so replacing the list with an empty one withdraws
the inference. A dynamic report alone cannot erase the list.
Structural validation covers the relation families the submission touches: the
subject's family before and after the write, following parent, original and
declared-child edges and candidate original references in both directions.
A violation already stored in an unrelated family does not refuse the submission.

The body ([workMetadataImportRequest](schema/workMetadataImportRequest.json))
carries up to four **independent** groups (`core`, `statistics`, `relations`,
`editions`); a group that is absent is left exactly as it was, and a group that
is present is a complete snapshot of that group — an unknown scalar is an
explicit `null`, and an empty array means the set is empty. A submission with
no group at all is refused.

Work detail presents both `original_rj` and `parent_rj` when available.
They refer to different hops. On the library wall, Enter in FIND opens an
exact held match first. Otherwise it opens the sole held match only if the
entire filtered result is present.
Multiple candidates without an exact match stay on the wall. Typing alone
does not navigate.

`relations` and `editions` are separate groups on purpose: `translation_info`
is available on DLsite's dynamic endpoint, `language_editions` only on its
static one, so a crawler refreshing sales cheaply must not be forced to
resubmit — or worse, silently blank — the group it did not fetch
(ADR 0009). `statistics` carries no `source`: sales are only ever reported
by DLsite. `fetched_at` must be UTC with nine fractional digits; other shapes
are `INVALID_TIMESTAMP` (400).

Within a group, a higher-priority source (DLsite) replaces a lower-priority one
(ASMR.one) outright. The same source needs a newer fetch to replace a complete
group. After deletion and re-collection, a missing edition list can be restored
at the retained timestamp only if its source and projected evidence match.
Skipped groups appear in `ignored[]` with `STALE_FETCHED_AT` or
`LOWER_PRIORITY_SOURCE`. Accepted groups can produce `warnings[]`.
`RELATION_CONFLICT` flags disagreements such as an edition list naming a
different original from an explicit chain. `RELATION_AMBIGUOUS` flags
competing claims or contradictory edition declarations. An incoming child
declaration cannot override the subject's report. For compatibility with
older catalogs, a named original can inherit an original from its parent
without causing `RELATION_ORIGINAL_CHAIN`. Only a named original whose own
report names an original forms a chain.
Anything structurally illegal — a self-reference, an
original chain, a cycle among effective parents, a malformed number — refuses
the **whole** submission as a 400 and writes nothing. An import never touches
personal data or copy bindings. The target must already be a scanned Work;
referenced relation and language-edition numbers remain external references
and never create catalog rows. Collection time is required and rescans preserve
the first scan time. Independent relation reports can predate collection and
are reused when a later scan creates the Work.

## Chain lookup

The exact number matches its own Work even without a copy. It also finds
held members of each connected original's family, including the original,
Chinese edition pages and translations, and confirmed later Japanese pages
of Chinese originals. For example, a lookup for either RJ01018238 or
RJ01018467 can find a held copy of the other.

A number may be external. A retained report with a resolved original, an
edition list naming the number, or a child declaration can connect it to a
family. Rejected guesses about edition direction do not establish membership.
A translation with no resolved original can still be found by its own number
or its effective parent's. Other filters, including library scope, apply to
all results after expansion. A Work appears only once, in the requested order.

## Listing filters, ordering and paging

Each work in a list or detail response carries `local_cover`: `null`, or
`{"copy_id", "rel_path", "version", "thumb_v"}` naming a `cover.{webp,jpg,jpeg,png,gif}`
the stored inventory holds in one of the work's copies (the first copy by
library and `rel_path`, then by name). Its bytes are served by the content route;
`version` is `<content_rev>-<mtime>-<size>`, so the address changes when the
inventory observes new bytes. `thumb_v` is the file's manifest `thumb_v`, so a
client showing it small loads it from the thumbnail route at its current
version instead. Clients show it ahead of `cover_url` and fall back to
`cover_url` when the image fails to load.

`cover_url` is the stored main-cover address, in list and detail responses
alike. The API answers no thumbnail address: a client wanting a small rendition
derives it from this one. Collection time is the first scan's `collected_at`; the work has no separate `created_at`.

`GET /api/v1/works` accepts exactly these parameters; anything else is
`INVALID_ARGUMENT` (400), so a typo cannot silently widen the answer.

| Parameter | Meaning |
| --- | --- |
| `q` | Literal substring of the work number or title. `%` and `_` are literal. A complete six- or eight-digit RJ number instead performs a [chain lookup](#chain-lookup). |
| `circle`, `language`, `library` | Comma-separated id lists; a work matches if it has any of them. |
| `voice_actor` / `source_tag` / `user_tag` | Comma-separated id lists, each **requiring** its `…_match=all\|any` companion (`MATCH_MODE_REQUIRED`, 400, if absent). |
| `tag` | Both tag vocabularies in one filter: comma-separated **groups**, each group `\|`-joined refs `s:<source tag id>` or `u:<user tag id>`. A group is one picked tag and matches a work carrying **any** of its ids (a name spelled by several entities is one group); **requires** `tag_match=all\|any`, which combines the groups. A malformed ref is `INVALID_ARGUMENT` (400). Intersects every other filter, `source_tag` and `user_tag` included. |
| `nsfw` | Compatibility adult flag: `true`, `false` or `unknown` (not reported). `false` includes both all ages and R15. |
| `age_category` | Exact age rating: `1` (all ages), `2` (R15), `3` (R18); intersects other filters. |
| `released_from` / `released_to` | `YYYY-MM-DD`, inclusive; works with an unknown release date are not in the range. |
| `rating_from` / `rating_to` | Integer 1–10, inclusive. |
| `unrated` | `true`/`false`. It **unions** with the rating range inside that dimension: `rating_from=8&unrated=true` means "8 or more, or not rated". |
| `favorite`, `has_copy` | `true`/`false`. |
| `multi_edition` | `true` lists [held members of multi-edition groups](#multi-edition-filter). `false` returns the complement under the same other filters. |
| `listening` | Comma-separated listening states (`listening`, `finished`, `none`); a work matches if its state is any of them. Any other value is `INVALID_ARGUMENT` (400). |
| `sort` / `direction` | `rj` / `release_date` / `collected_at` / `rating` / `listened_at`, and `asc` / `desc`. `listened_at` orders by the work's latest Listening Position update. |
| `limit`, `page` | Page size and 1-based page number (below). |

Different dimensions intersect. An absent `limit` is 50; a supplied one must be
an integer 1–200, so `limit=abc`, `0`, `-1`, `201` and `1.5` are all
`INVALID_PAGE` (400) rather than being replaced or clamped. An absent `page` is
the first; a supplied one must be an integer of at least 1, so `page=0`, `-1`,
`abc` and `1.5` are `INVALID_PAGE` too. A page past the end answers an empty
`works` with the same `total`, which is what a caller corrects against.

Pages are offsets into one total order: unknown release dates, unrated works and
never-listened works always sort last, in either direction, and equal sort values are broken by work
number, so consecutive pages of an unchanged catalog neither repeat nor skip a
row. There is no cross-request snapshot: a concurrent change can move a work
across a page boundary, and `total` is counted with each page.

Listing items ([workListResponse](schema/workListResponse.json)) omit the note
text, full edition list, relation details and file tree; use
[workDetailResponse](schema/workDetailResponse.json) and
[workContentResponse](schema/workContentResponse.json) for those.

### Multi-edition filter

Group held works by resolved original and count distinct slots among
`JPN`, `CHI_HANS` and `CHI_HANT`. A group qualifies with at least two.
Copies in all libraries count, including offline libraries. The `library`
filter then restricts which members appear. The list, total and facet counts
use the same rule.

The original occupies its own slot, which can be Chinese. A page and its
same-language translations count once. Multiple copies, subtitles and
entries in a source list alone add no slots. A held original without a
report can count when confirmed members agree on its number and uniquely
identify its slot. An ambiguous original does not count as Japanese by
default. A member with no known original or slot, a language-free
work and a work without copies never qualify.

### Random work

`GET /api/v1/works/random` takes exactly the listing's filter parameters plus
`sort` and `direction`, and an optional `exclude=<work number>` (6- or 8-digit,
either case; anything else is `INVALID_ARGUMENT`, 400). `limit`, `page` and any
unknown parameter are `INVALID_ARGUMENT` (400, `unknown query parameter: <name>`).
The answer is `{"rj", "index"}`: the work's canonical number, and its 0-based
position in `GET /api/v1/works` under the same parameters, so
`page = index / limit + 1` locates it for any page size.

The pick is uniform among the listed works whose listening state is `none`
(never listened to), and uniform among all listed works when there is none.
`exclude` names the work the caller is already on: it is passed over while any
other work is listed, and returned only when it is the sole match. A filter that
lists nothing is `WORK_NOT_FOUND` (404). Each call draws afresh; like the
listing, the answer is not a snapshot, so a concurrent change can move `index`.

作品 Core、列表与详情的 `age_category` 使用 `1`（全年龄）、`2`（R15）、`3`（R18），
未报告时为 `null`。导入拒绝其他数字及与 `nsfw` 冲突的值；指定分级时自动同步兼容
`nsfw`（仅 R18 为 true）。只有旧 `nsfw=true` 可确认为 R18，`false` 不推断为全年龄。
DLsite 保存其原始分级，ASMR.one 仅提供布尔值时遵循同样规则。界面年龄筛选只有
三档和全部；未报告的年龄不显示标签，也不显示 UNKNOWN，仍可在全部中找到作品。
旧库升级保留所有作品和个人数据；非 R18 作品需全部刷新才能恢复准确年龄档位。

Metadata refresh and copy cover delivery are described in [Rename and metadata refresh tasks](tasks.md#metadata-refresh-task-schema-version-1).

作品 Core 的 `language` 声明当前 RJ 自身的语言，列表和详情顶层的 `language`
及列表 `language` 筛选优先使用它；为空时兼容回落到已解析的翻译关系语言。
`relations.language` 和 `editions.items[].language` 仍描述翻译关系与语言版，含义不变。
DLsite 从现有 product.json 的 `options` 按 `#` 分隔精确提取语言码，多语言优先
`CHI_HANS` → `CHI_HANT` → `JPN`，其后按 ENG、CHI、KO_KR、SPA、GER、FRE、IND、ITA、
POR、SWE、THA、VIE、RUS、OTL 的顺序选择；仅有 `NM` 时表示“无语言限制”。
`DOT` 是官方翻译标记，不作为语言；没有已识别的语言码保持 `null`，不能推断为 NM 或日语。
Core 导入仅接受上述语言码或 `null`，遵循完整快照和来源优先级规则。
界面语言筛选提供简中、繁中、日语、无语言限制、[多版在库](#multi-edition-filter)及全部。详情显示当前语言。

### 旧库的版本关系

发布库升级保留已接受的组时间、报告和清单。新增的静态证据初始为空，旧关系的版本槽可以为空。
旧译作沿用已知的关系语言，传统中文翻译链中有原作自述且缺少槽信息的原作兼容日语槽。
升级不从旧清单推测已丢失的日语编号。请使用[全部刷新](tasks.md#repairing-historical-editions)
重新取得各作品的静态清单和报告，同时补齐标题语言和原作的 JPN 与 NM 等商品语言。开发库按开发库重建流程更新结构。
