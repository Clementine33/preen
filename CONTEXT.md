# Preen

Preen organizes audio collections by comparing observed media with desired audio outputs. A media library IS the workbench: its folders are browsed, organized and converted there, and one shared Workset holds the current folder batch for every Task.

## Language

### Work catalog

**Work**:
One audio work, identified by its work number: the immutable identity, and the
whole reason two directories holding the same work share one entry. It is
discovered by scanning a directory whose *name* carries exactly one work number
— there is no other way to create one. Its metadata comes from a source, its
relations from the source's own report, and the user's rating and tags from
this deployment's single user.
_Avoid_: Treating a directory as the work, or a work as a copy of one.

**Work Number**:
The canonical form of a work's identity: `RJ` plus eight zero-padded digits.
Six-digit and eight-digit spellings of the same number are the same work; a
seven-digit run is not a work number at all. In a directory name the number
may be welded to a title on either side (`RJ123456Title`); its neighbouring
characters are never inspected.
_Avoid_: Using the source's own spelling as the key.

**External Work Reference**:
A source-reported Work Number used to describe a relationship, whether or not
that number has ever been collected. An uncollected reference carries a number,
language, relationship and source link, but no personal data or full Work detail.
_Avoid_: Relation Placeholder; treating a source mentioning a number as collecting a Work.

**Relation Report**:
A source's account of one numbered work's role, language, original, parent and
declared children, with its provenance and observation time. The subject need
not be collected, and keeping its report does not collect it.
_Avoid_: A resolved relationship; a full external Work entry.

**Copy (Work Binding)**:
One scanned Work Root bound to one work. The binding is maintained by scanning and directory rename
and identified by the library and the relative path, so re-scanning keeps it
and a directory that stops naming a work is simply unbound. It carries no
foreign key to the inventory: a rescan deleting rows must never delete a work
or its personal data.
_Avoid_: Treating a copy as the work, or as a file.

**Source Data Group**:
One independently submittable slice of a work's source metadata — `core`
(the basic description), `statistics` (sales), `relations` (the translation
report) and `editions` (the language edition list). A group is submitted as a
complete snapshot or not at all, because the upstream channels differ: sales
and the translation report come from DLsite's dynamic endpoint, while the
edition list exists only on its static one.
_Avoid_: One combined snapshot that forces a crawler to resubmit what it did
not fetch.

**Age Category**:
The source's explicit age rating: all ages, R15 or R18. Missing source information
stays absent and has no visible UNKNOWN label. The compatibility NSFW flag only
identifies R18; a false flag cannot distinguish R15 from all ages.
_Avoid_: Treating every non-R18 work as all ages.

**Metadata Refresh**:
A request to retrieve source data groups for explicitly selected existing Works.
Missing-only refresh fills unreported groups; dynamic refresh renews sales and
relation reports; full refresh renews all groups. Necessary external Relation
Reports may be retrieved without collecting their subjects.
_Avoid_: Collecting sibling translations or following every language edition.

**Source Preview** (来源预览):
A look at what the source says about one Work Number, collected or not, as a
Metadata Refresh would import it, with which editions are Held right now. It
collects nothing: no Work, Relation Report or cover comes from it.
_Avoid_: A temporary Work; an import; a refresh of a Work that does not exist yet.

**Preview Snapshot** (预览快照):
The source's answer a Source Preview kept for one Work Number and Tag Language.
It is usable for 7 days from its retrieval, by later previews and by a
missing-only Metadata Refresh, and keeps that retrieval time when imported.
Its relations are never imported.
_Avoid_: Treating it as stored metadata of a Work, or as freshly retrieved.

**Tag Language**:
The selected language for source tag names. It does not select a Work's title
language or its circle: edition titles follow their own language.
The circle comes from the original, even when the original is Chinese.
_Avoid_: A title translation preference; the translator as the work's circle.

**Unreferenced Source Entity**:
A source-provided tag, voice actor or circle that no Work currently carries,
regardless of its name or language. User-created tags and classification
settings remain personal vocabulary even when no Work uses them.
_Avoid_: Treating a Japanese name or a change of Tag Language as proof that a tag is unused.

**Original**:
The Work at the root of a group of Language Editions. Its own language may
be Japanese or Chinese. A later Japanese edition of a Chinese original is an
edition page like any other.
_Avoid_: Assuming that the Japanese slot always identifies the original.

**Chinese Translation Chain**:
An original, a simplified or traditional Chinese edition page and any
translations of that page. An edition page can be sold and Held in its own
right, with no translations. Each translation has its own Work Number even
when its title matches the page. Chains that share an original are siblings.
_Avoid_: Treating the edition page as an alias that replaces a translation's identity.

**Unlisted Edition Page** (未上架版本页):
An edition page whose Work Number a source's edition list names, while the
source itself has no page for that number. It may never have been published, or
may have been withdrawn together with its translations.
_Avoid_: "占位作品", "幽灵 B"; treating a number the source could not be asked about as unlisted.

**Chain Lookup**:
A search by Work Number that answers with that number's own Work, Held or not,
and the Held Works of every original the number connects to. These include
the original, its Chinese pages and translations across sibling chains, and
a confirmed later Japanese edition of a Chinese original. The number may be
the original's, an edition page's or a translation's, collected or not.
Both kinds of result stay subject to the search's other filters, including
its Library scope. A number
nothing connects to a Held Work finds at most its own Work.
_Avoid_: "关联作品搜索"; expecting a lookup to reach numbers no report or edition list mentions.

**Language Edition**:
One slot in a work's chain, identified by its language and represented by a
single Work Number. The tree shows JPN, CHI_HANS and CHI_HANT in that order.
One product occupies at most one slot, even when it ships subtitles in several
languages. An edition can be held through its page or any translation under it.
A language-free (NM) work has no language edition.
_Avoid_: Calling an edition a "version", or treating the edition page as the thing that is collected.

**Multi-Edition Work**:
A Held Work in a group with at least two distinct Held Language Editions
of the same Original. The Original occupies its own language slot. A page
and all its translations in that slot count once across all Libraries,
including offline ones. A language-free (NM) Work never qualifies.
_Avoid_: "多版本", "多语言" or "multi-version"; counting translations instead of
editions; confusing it with one Work declaring several languages.

**Declared Languages**:
All languages a product declares in its options. Its preferred one determines
the catalog language and language filter. Its Language Edition can differ.
For example, a Japanese original with simplified Chinese subtitles can list
under CHI_HANS while occupying JPN in the tree.
_Avoid_: Calling such a Work a Multi-Edition Work, or reading its listed language as all it ships.

**Held**:
A Work that has at least one Copy in any Library right now, online or not. An
edition is held when its root or any translation under it is held. A collected
Work that has lost every Copy is not held; an uncollected external reference never is.
_Avoid_: Using "collected" (first found by a scan, retained while the Work record exists) to mean held.

**Relation Evidence / Resolved Relation**:
*Evidence* includes the source's Relation Report, its declared children and
the subject's own language edition declarations. The subjects need not be
collected. *Resolved* is what this build derives from the
evidence: the role, language, original and parent a reader sees. Evidence may
contain a conflict, which is stored and warned about; the resolved value is
recomputed whenever evidence changes, and being derived it never blocks a
deletion.
An edition page resolves as a parent even when it has no children. This role
describes its place in the chain and says nothing about who translated it.
_Avoid_: Reading the derived relation as a source of truth about references.

**Format Preference**:
The user's ordered list of audio formats. A Work's effective format is the
first listed format it ships; its track lists then show and play only that
format. A Work that ships none of them keeps every format. The list belongs to
the deployment's single user, not to one browser, and an empty list prefers
nothing.
_Avoid_: Calling it a filter (the wall filters works, not formats) or a default format.

**Rendition**:
One complete set of a Work's tracks, told apart by its folders once format
markers are removed — with and without sound effects, with and without BGM.
Every format of the same track meets in one Rendition; a Work whose tracks
share one folder has a single Rendition. Its tracks keep the Work's own
track order.
_Avoid_: Variant (a Variant Group is one track's formats), Version Scope,
Language Edition.

**Listening Position**:
Where the deployment's single user last stopped in one Rendition of a Work:
a track, the seconds into it, that track's place among the Rendition's
tracks, and when. It is personal data of the Work — one per Rendition,
overwritten as listening moves on, kept when Copies come and go, though it
never by itself keeps the Work collected — and it
names the track, never a file or format, so it survives conversion and a
change of Format Preference. Continuing a Work continues its most recently
updated Rendition. A silent play (no audio behind it) never records one.
_Avoid_: Progress (scan and task progress), history (no listening log is kept).

**Finished**:
The fact that the user listened through to the end of a Rendition's last
track, and when. Reaching it clears that Rendition's Listening Position;
playing it again starts a new one without un-finishing it. A Work is
finished when any of its Renditions is; Renditions never finish each other.
_Avoid_: A completion percentage or remaining-time threshold; ending a queue
that stopped early because a format was missing.

**Video**:
A video file a Work ships, only ever watched on its own, outside the work's
track queue. It is never a track, never subject to the Format Preference or a
Desired Audio Profile, and never planned, converted or judged obsolete.
_Avoid_: Treating a video as a track or as an audio source.

**Timed Lyrics**:
The time-coded lyrics (LRC, WebVTT or SRT) paired with one track of a Work: a pair
the user made by hand wins over the file sharing the track's base name. A track
may have none; plain text a Work ships is a script to read, not Timed Lyrics.
_Avoid_: Subtitles, script (a script is read, not followed).

**Lyrics Window**:
A floating window that follows the Timed Lyrics of whatever track is playing,
on any page, until the user closes it. It shows lyrics and drives the player;
it never chooses what plays. Where it lives (a browser picture-in-picture
window, a Desktop Shell's own window) is not part of the concept.
_Avoid_: PiP (one way to host it), desktop lyrics, mini player.

**Wall View**:
What the work wall lists and how: its Library scope (one Library or all),
filters, FIND text, order, page, page size and the selected Work. A link to
the wall names a complete Wall View, so the same link lists the same range
anywhere. Coming back to the wall through its global entry returns to the last
Wall View of the session; changing the wall's Library drops the previous
Library's picks; opening a Library's workbench does not change the wall.
_Avoid_: Filters (only part of it), the wall's state (it also has a Wall Return).

**Wall Return**:
How far the wall was scrolled when the user left it, by any way. It belongs to
that one visit: stepping back to it restores it once and keeps the selected
Work in view; reaching the same Wall View any other way only brings its
selected Work into view.
_Avoid_: Treating it as part of the Wall View; a link never carries it.

### Collections and workbench

**Work Collection**:
A user-curated, ordered set of complete Works, independent of Libraries and physical Copies. A Work may belong to several collections; losing its Copies does not remove its membership. Its **saved order** is the user's arrangement and changes only by moving a member; viewing it sorted by another key never rewrites it.
_Avoid_: A track playlist, a Workset, a Library, or the act of finding a Work on disk during a scan (`collected_at`).

**Favorites**:
The built-in Work Collection representing the user's favorite Works. Its membership is the favorite flag; it can be reordered but cannot be renamed or deleted.
_Avoid_: A second favorite marker synchronized with collection membership.

**Library**:
A named media collection rooted at one directory, whose scanned inventory supplies the member directories and media facts. Library roots are disjoint: neither root contains another Library root; sibling roots remain independent. It owns the workbench: entering a library is entering its overview, its browsing, its conversion record and its file management. Its deletion removes its entry (and that entry's shared Workset) but never the media.

**Default Library**:
The one Library the user names to open first when a session has no place of its
own yet: the wall's remembered Library, if any, comes first, and with no Default
Library the newest-added Library is used. It names one concrete Library, never
"all". It belongs to the deployment's single user, not to one browser, and
clearing it returns to the newest-added Library. A Default Library that no
longer exists counts as none.
_Avoid_: The workbench's active Library (the one last entered in this session), a Library's sort position.

**Work Root**:
The first directory in a Library descendant chain whose name unambiguously carries one Work Number. Its whole subtree belongs to that independent work, even when an internal directory also carries a Work Number.
_Avoid_: Treating every RJ directory inside a work as another copy.

**Classification Directory**:
A directory organizing paths above Work Roots, with no work binding of its own. Its descendants may contain independent Work Roots.
_Avoid_: Selecting a category as one processing member.

**Library Scan**:
Observing one whole Library root and reconciling its inventory with what is on disk. Symbolic links below the root are left out of the inventory. When a directory's entries have provably not been added, removed or renamed since it was last listed, and no change has been signalled inside it since, the files directly inside it are carried over rather than observed again. A file rewritten in place inside such a directory is therefore noticed only by an Automatic Scan of a watched Library, a Full Rescan or a Member Files refresh, and a change made moments before the scan, while the client still reports the directory's earlier state, may be noticed by a later scan rather than this one.
_Avoid_: "Incremental scan" — the scan still accounts for every directory, it only re-observes fewer files.

**Automatic Scan**:
A Library Scan, or a scan of selected Work Roots, that Preen starts on its own rather than at the user's request. It never wakes sleeping storage: it runs only at a Wake Opportunity, after a change was signalled, or on a timer for a local Library whose storage class is ssd. It is never a Full Rescan.
_Avoid_: "Watch scan", "monitoring" — the change signal only marks what to look at, it observes nothing itself.

**Catch-up Pending**:
The state of a Library whose inventory may lag what is on disk and that needs an Automatic Scan at its next Wake Opportunity (for a local ssd Library, at its next hourly scan instead): after a restart, after a lost change signal, and again an hour after each successful scan of a Remote Library or a Library with a watch error.
_Avoid_: Treating it as a failed scan.

**Wake Opportunity**:
A moment Preen knows a Library's storage is already awake: its Member Files were just opened or refreshed, a non-batch execution, rename or file management on it just ended, or a change was signalled in it.
_Avoid_: Probing the disk's power state.

**Remote Library**:
A Library the user marks as reached over the network. Preen never listens for changes in it, so its inventory follows the disk only through Automatic Scans at Wake Opportunities and manual scans.
_Avoid_: Detecting remote mounts automatically.

**Full Rescan**:
A Library Scan that observes every file, carrying nothing over. It is the way to pick up files that external tools rewrote in place.
_Avoid_: Treating it as a repair for anything other than in-place rewrites.

**Unaddressable Name**:
An on-disk file or directory name that cannot be represented as text, such as a Shift_JIS name extracted on Linux. A Library Scan reports it and leaves it — and everything beneath it — out of the inventory; Preen never renames it. The user renames it outside Preen, and the next scan observes it normally.
_Avoid_: Treating it as a corrupt file, or "repairing" it by guessing its encoding.

**Album Folder / Planning Root**:
A Work Root of a Library, including its descendants. It is listed whether or not it holds audio, and each selected root is an independent boundary for classification, association and planning.

**Workset (shared folder batch)**:
The current ordered set of member directories selected in one Library, by the user or by an **Automation Run**, bounded by a limit the API states; it is replaced as a whole or grown by adding members, never shrunk. At most one exists per Library; conversion, metadata refresh and directory rename reuse the same members, including directories without audio. Replacing the batch replaces every activity's settings, current plan and execution results. The product entry keeps the name 工作集.
_Avoid_: One batch per Task; multiple named collections per Library; permanent per-record history.

**Member / Member ID**:
A scanned Work Root selected into one processing record. Its library-relative path (`rel_path`) is the durable data identity — a rescan cannot renumber it, and file management addresses items relative to it — `member_id` is the record-scoped identity the conversion routes carry, and `dir_id` is the identity its *page address* carries.
_Avoid_: Scan folder ID, list index, or the absolute path as member identity.

**Directory Identity (`dir_id`)**:
The navigation identity of one member directory, derived by the backend from a fixed version marker, the library, the canonical identity of its root and the directory's stored relative path. Page addresses and the tree routes carry it instead of the path, so an address names no folder. It is stable across rescans and restarts, unknown again once the directory is renamed, and it is never an access credential.
_Avoid_: Treating it as a permission, or confusing it with the data identity `rel_path`.

**Member Files / Current Files**:
What the shared file module shows for one member: the directory's contents as the last scan recorded them, refreshed when the page is entered. It serves every caller — the overview's browsing and a conversion member's page alike — and it reads no draft and interprets no plan.
_Avoid_: Conversion file browser; a page-owned tree.

**Plan Review**:
The read-only view of one member's frozen plan: what will be kept, deleted or generated, and which planned outputs do not exist yet. It is built from the frozen plan, never from the latest scan, and it never manages files.
_Avoid_: Using the current-files tree as the plan's view.

**Direct File Management**:
Renaming one item, moving one item inside its member, and soft-deleting one or more items into `Delete/<work name>/` beside the Work Root, without a plan. It validates its own paths and conflicts, reports per-item results, and never overwrites a destination.
_Avoid_: Treating these writes as a conversion step; disguising them as a plan.

**File Management Admission**:
The process-wide rule that direct file management and the managed task paths (scan, planning, execution) never interleave: one side is refused while the other is in flight, checked and registered atomically. Library deletions take the same slot.
_Avoid_: Frontend-only disabling; a queue of waiting file operations.

**Workset Operation**:
An independent business activity on a Workset's shared members, owning its draft, participation scope, planning sessions and its current plan. Conversion, metadata refresh and directory rename are the available activities; each reuses the same selected batch and retains its own settings, plan and results. An **Automation Run** may run them one after another; that order does not make one a step of another.
_Avoid_: Workflow step; filesystem Operation when referring to this activity.

**Participation Limit**:
The most participating members one Task will plan in a single Planning Session, declared by the Task itself and checked when planning starts; excluded members do not count. It is separate from the Workset's own member limit, which bounds what the shared batch may hold for every activity; a Task without one is bounded by the batch alone.
_Avoid_: A smaller batch per Task; truncating the members a plan covers.

**Operation Draft**:
The saved common settings, member field overrides and participation choices of one Workset Operation.
_Avoid_: Batch Draft, Workset-wide Workflow Draft.

**Automation Run**:
One unattended pass of a Library's enabled **Workset Operations** over one batch of **Copies**, in an order the system fixes, each planned and executed without **Plan Review**. A member goes on to the next Operation only while its **Unattended Verdict** passes it.
_Avoid_: Workflow, pipeline, job; treating the Operations as stages of one plan.

**Unattended Verdict**:
A **Task**'s judgement of one member's planned or executed result inside an **Automation Run**: *pass* (go on), *attention* (the user must act) or *defer* (conditions are not met yet or the state underneath changed; try again at the next **Intake**).
_Avoid_: Approval, auto-approve.

**Intake**:
An **Automation Run** over all pending and attention **Copies** in a Library's **Intake Ledger**. A successful manual **Library Scan**, including a **Full Rescan**, requests Intake even when it enrolled no new Copies. A successful **Automatic Scan** requests it only when that scan enrolled at least one new Copy. The Library must have an enabled step and an unfinished Copy for a run to start. A Library's first scan never starts one. A busy **Workset** or a batch beyond its limit refuses the run without queuing it. The product calls it 入库整理.
_Avoid_: Auto-scan or watch (these concern observing changes), import (no file moves).

**Intake Ledger**:
A whole-library scan enrolls new **Copies** created after automation was enabled whose **Works** had no Copy in the Library before that scan. The ledger holds only Copies that **Intake** has not settled: pending, or needing attention with the Operation and reason they stopped at. A Copy leaves it when an **Automation Run** passes it through every enabled Operation or when the user ignores it, and does not come back.
_Avoid_: Treating the **Workset**, which any replacement discards, as the record of what is unsettled.

**Common Settings**:
The current values inherited by members without an explicit override for the corresponding setting group. Each Task kind holds one deployment-wide set, which exists without any record; every editable Operation Draft carries a copy that moves when the set is saved.

**Field Override**:
An explicit member-specific replacement of conversion mode, no-effect tags, other-directory tags, matched targets, unmatched targets or isolated-version targets. Other groups keep inheriting; an explicit empty value or a value equal to the common value still counts as an override.

**Effective Settings**:
The settings resolved for a member from common values and its field overrides, together with each group's common or member source.

**Excluded Member**:
A member that does not participate in one Workset Operation but retains its membership and configuration relationships.

**Batch Edit**:
An explicit edit of selected setting groups for a fixed member list. Unedited groups and members outside that list retain their existing settings and inheritance.

**Classifier Tag Library**:
Reusable literal tags, comprising separate installation defaults for no-effect matching and other-directory isolation, plus shared user-saved custom strings. Drafts carry their own chosen tag values.

### Planning and review

**Task**:
One kind of work a Workset Operation can carry: it owns that work's draft document shape, its planning pass, its input facts and its execution. The generic workset module names the kind and payload schema version but never reads a task's payload; conversion, metadata refresh and directory rename supply their own task content.
_Avoid_: Workflow, job, plugin.

**Directory Rename Proposal**:
A member's proposed directory basename, rendered from one common naming
template and the bound Work's metadata. It preserves that Work Number and records
the raw name, cleaned name and any reason the proposal is blocked.
_Avoid_: Renaming the Work; a member-specific naming override.

**Plan**:
A reviewable proposal of media decisions and required filesystem changes, produced before execution.

**Plan Snapshot**:
The frozen payload of one Plan Revision as its Task wrote it: opaque to the generic workset module, carries `kind` and `schema_version` so a reader knows what it is looking at.

**Plan Revision (current plan)**:
The immutable proposal one Workset Operation currently holds: its draft, member participation, effective settings and sources, input facts and results are frozen. Publishing a new one retires the plan it replaced, with its payload and execution results, in the same transaction — each activity keeps one plan.
_Avoid_: Revision history; browsing an older plan of a record.

**Planning Session**:
An asynchronous attempt to produce a complete Plan Revision from frozen settings and member inputs. Only successful completion replaces the operation's current plan; failure, cancellation or interruption leaves the previous plan exactly as it was.

**Planning State**:
The operation's relationship to planning: unplanned, planning, planned, needs planning or orphaned. It is distinct from input validity and the proposal's results.

**Input Facts**:
What a plan was made from: per Planning Root, the identity, inventory fingerprint and entry count observed at planning time. The Task says how to recompute them and what counts as moved.
_Avoid_: Snapshot token, ETag.

**Execution Session**:
The asynchronous, durable run of one Plan Revision, across the whole revision or the members selected for this run. It is cooperatively cancelable, retains each committed result across interruption and does not resume automatically. Audio execution commits its frozen file decisions; metadata execution refreshes each distinct Work and records any cover demands for the selected Copies. Directory rename execution applies frozen basenames while retaining the Copies and recorded media outcomes.
_Avoid_: Treating a cover delivery's later failure as a change to the execution's final result.

**Member Result**:
What one Execution Session did to one member: the outcome of each of the member's components, the files it wrote, cleaned up or left unexecuted, the files the plan kept, and why a component stopped. A member outside the session's scope has none. The session's own progress is the sum over its members; a successful member is read on demand rather than listed.
_Avoid_: 作品 or 批次 for this — a Work is a metadata identity and the Workset is the batch; per-component file lists as the session page's content.

**Metadata Refresh**:
An independent activity that fills missing source groups, refreshes dynamic groups or refreshes all groups for the Works bound to selected member directories. Copies of the same Work share one metadata result; an unbound member is skipped.
_Avoid_: Making a directory scan depend on an upstream metadata request.

**Main Cover**:
The source's main artwork, stored as one `cover.{ext}` in a Copy's directory. It retains the source format; its source URL also supplies derived remote thumbnails. Sample artwork remains separate.
_Avoid_: Treating scaled variants of the same artwork as separate cover requirements.

**Cover Demand**:
An execution's request to deliver a Main Cover to one selected Copy. It can be stopped or retried independently; demands for the same Work that are pending at the same time share one transfer while each Copy keeps its own publication result. Pending delivery resumes after interruption; a stopped demand requires an explicit retry.
_Avoid_: Extending a metadata Execution Session until its covers finish.

**Outbound Proxy**:
The single deployment-wide setting for how the server reaches metadata sources, the cover CDN and GitHub (for the Update Check): following the system proxy of the computer the server runs on (the default), through one user-entered proxy URL, or directly. It takes effect for the next upstream request.
_Avoid_: Upstream Proxy (upstream names the metadata sources themselves, not the direction this server connects); Proxy alone; the development `/api` proxy and the HTTPS reverse proxy in front of a deployment are different things.

**Obsolete Audio Handling**:
The whole-operation choice of what happens to replaced and obsolete audio at execution: soft (moved to `Delete/<work name>/` in the Work Root's parent directory, preserving the work's internal paths and recoverable) or hard (removed). It is a draft setting, never a per-member override; the plan freezes it and the run uses the frozen value.
_Avoid_: Delete mode as a per-run option.

**Input Validity**:
Whether a revision's recorded inputs still agree with the current observed inventory: valid, stale or unavailable.

**Member Input**:
One member's planning input in the current plan: none (excluded, or it gave the plan no input), missing (its folder was absent when the plan froze), stale (its observed inventory no longer matches the frozen one), unavailable (the record has lost its library, so nothing can be validated) or valid. It is the per-member counterpart of Input Validity.
_Avoid_: Reusing Input Validity's values for one member.

**Member Conclusion**:
What the current plan concludes for one member: whether it is excluded, its Member Input, whether it owns plan units, and the task's own verdict for it. Everything except the Member Input is fixed by the frozen plan. Member lists show it without reading any member's plan units.
_Avoid_: Deriving it in the browser from the whole plan.

**Deleted Library**:
A Library entry the user removed: its processing record, plan and execution results are deleted with it, while the media files and the `Delete/` recovery directory on disk stay untouched. There are no orphaned records left behind to review.

### Audio reconciliation

**Plan Policy**:
A declaration of no-effect tags, other-directory tags, desired audio outputs for each partition and the conversion mode used to reconcile them.
_Avoid_: Slim/prune mode, user-composed conversion and cleanup steps.

**Filter Match / Classifier Partition**:
Whether an audio file's Planning Root-relative path contains a no-effect tag, ignoring case. The partitions are `matched` (UI “无音效”) and `unmatched` (UI “有音效”); these labels describe rule matching, not proof of audio effects.

**Version Scope**:
The main scope of one Planning Root, or the subtree of its outermost directory
segment matching an other-directory tag. Each actual matched root is independent;
files aggregate only inside their scope. No-effect classification still reads
the full original work-relative path. An unknown directory stays in the main
scope until a rule isolates it.
_Avoid_: One combined “other” bucket; isolating no-effect format directories.

**Desired Audio Profile**:
The exact managed audio outputs wanted for one classifier partition: at most one lossless output and one encoded output. It is the partition's final shape — media of an output it does not declare is obsolete once the declared set is reached, and a profile that declares nothing means the partition holds no managed audio at all.
_Avoid_: User-facing generation policy such as always or if missing.

**Target Encode Specification**:
The codec and quality required for an encoded output, such as MP3 at 320 kbps, against which existing encoded media is assessed.

**Media Facts / Observed Inventory**:
The observed files and their properties, including paths, codec, size, modification time and bitrate. These facts describe available inputs rather than desired outputs.

**Media Facts Pass**:
One automatic background walk over every file whose media facts are still unknown, across every library, started by a scan, a member refresh, an execution that changed files, or startup. Any other work stops it; it resumes where it left off, or starts over when that work recorded new files, and it never refuses that work. A file that cannot be measured stays unknown and is tried again on the next pass.
_Avoid_: Media facts task (a Task is something the user starts through the task seam); a per-library pass or queue (there is one pass, and at most one next pass); treating it as a gate holder.

**Component**:
A transitive association of audio files sharing a parent directory or track stem within one Planning Root, Version Scope and classifier partition. It is the safety boundary for blocking changes and, in strict mode, maintaining encoded-output consistency.

**Variant Group**:
The files representing the same logical track within a Component, grouped by stem.

**Qualified Source**:
Observed lossless audio from which a requested output can be generated. Lossy audio is never a conversion source: not for a lossless output, and not for a codec change either, so a 256 kbps MP3 is no source for a 256 kbps AAC target.

**Conversion Mode**:
`strict` enforces Component-wide encoded consistency; `available_sources` preserves satisfied outputs and generates unsatisfied targets where qualified sources exist. Source ambiguity and safety conflicts remain blocking in either mode.

**Unknown Bitrate**:
An observed encoded file whose bitrate cannot be established, so it cannot be assumed to satisfy the target quality.

**Unmet Target**:
A desired output that cannot be supplied from available qualified sources in `available_sources` mode. The Variant Group it belongs to is left exactly as it is — existing media preserved, nothing removed — and the fact is disclosed separately from blocking conflicts; it does not by itself prevent execution.

**Decision**:
A reviewable conclusion such as keep, delete or encode, with its reason. A keep decision requires no filesystem change.

**Operation**:
An executable filesystem change derived from a Plan's Decisions, such as encoding or deletion.
_Avoid_: Workset Operation when referring to a file change.

**Reconciliation**:
Comparison of observed variants with their Desired Audio Profile to produce Decisions and required Operations under the chosen Conversion Mode.

### Operations and diagnostics

**Desktop Shell**:
The native application that puts Preen on a user's desktop: it shows the same web
application in its own windows and runs the Preen service as its own child,
starting it on launch and releasing it on quit. It is a host for the service,
not a second implementation of it; whatever the service does in a container it
does the same under a Desktop Shell.
_Avoid_: Desktop host, desktop client, desktop app (for the service it hosts).

**Diagnostic Log**:
The running service's own account of what it did and what went wrong, written for whoever operates or debugs the deployment. It is never read back to show business state: a failed scan, plan or execution is told by its own session or processing record, and the Diagnostic Log only adds why. It does not survive a restart inside the application; the container or Desktop Shell that captured the output keeps the older lines.
_Avoid_: Log for a processing record, execution result or listening history; treating it as an audit trail.

**Log Export**:
A file of the recent Diagnostic Log that the user downloads from the application to attach to a bug report. It is a snapshot to hand over, not a place to browse or search.
_Avoid_: Log viewer.

**Update Check**:
The one check per service process, made at startup, of whether GitHub has published a newer stable release than the running version. Its answer lives in memory only and is `checking`, `available` or `none`; a development version skips it, and a failed check reads as `none` rather than as an error, leaving only a line in the Diagnostic Log. It only informs: the user opens the release page and updates by hand, so the service never downloads or installs anything.
_Avoid_: Auto-update, upgrade check (neither the service nor the Desktop Shell replaces itself); version check (the Preen version is read from health, not compared).
