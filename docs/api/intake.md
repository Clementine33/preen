# Intake Ledger

[API reference](../api.md) · [JSON schemas and endpoint/event bindings](schema/contracts.json) · [Common conventions](common.md)

The Intake Ledger (入库整理, ADR 0021) lists the copies of one library that an
intake run has not finished. It stores two states only: `pending` (waiting for a
run) and `attention` (a run stopped on it). A finished or ignored copy has no
row.

## Endpoints

| Method | Path | Auth | Status | Schema / Response |
| --- | --- | --- | --- | --- |
| GET | `/api/v1/libraries/:id/intake?limit=…&page=…` | yes | 200 | [intakeLedgerResponse](schema/intakeLedgerResponse.json) |
| POST | `/api/v1/libraries/:id/intake/workset` | yes | 201, 200 | Req: [intakeWorksetRequest](schema/intakeWorksetRequest.json) · Res: [recordCreateResponse](schema/recordCreateResponse.json) |
| DELETE | `/api/v1/libraries/:id/intake/copies/:copyId` | yes | 204 | — |
| DELETE | `/api/v1/libraries/:id/intake/copies?state=pending\|attention` | yes | 200 | [intakeIgnoreResponse](schema/intakeIgnoreResponse.json) |

An unknown library is 404 `LIBRARY_NOT_FOUND` on every route.

The ledger is written by two paths: the scan merge enrolls copies, and an
Automation Run (below) settles them. The routes here only read and ignore.

## Reading

`pending` and `attention` count the library's rows by state, whatever the page.
`items` is one page of the `attention` rows ([intakeLedgerItemResponse](schema/intakeLedgerItemResponse.json)):
`copy_id`, `work_code`, the copy's library-relative directory `rel_path`, the
`step` it stopped at (`metadata_refresh` or `rename`) and the `reason_code`;
`step` and `reason_code` are `null` while no run has recorded them. `updated_at`
is when the row last changed. `run` is the library's latest Automation Run
([intakeRunResponse](schema/intakeRunResponse.json)), `null` before its first.

`limit` and `page` follow the work listing: an absent `limit` is 50 and a
supplied one an integer 1–200, an absent `page` is the first and a supplied one
an integer of at least 1, anything else is `INVALID_PAGE` (400). A page past the
end answers empty `items` with the same counts. Rows are ordered by `rel_path`
then `copy_id`, so consecutive pages of an unchanged ledger neither repeat nor
skip a row.

## Loading the attention copies

`POST …/intake/workset` replaces the library's current Workset with every
`attention` copy of the ledger (all of them, not one page) so the user can work
them in the existing metadata and rename pages (ADR 0021). It is the shared
[record creation](worksets.md#creating-the-current-record) with a selection the
server builds from the attention rows, and answers as it does: the same
response, `Idempotency-Key` handling and conflicts. It is a user replacement,
not an unattended one: a replaced Workset's unfinished cover deliveries are
canceled, and its drafts and overrides are discarded. The body carries
`expected_current_id`, the Workset the caller saw as current (absent when it saw
none); a mismatch is `RECORD_REPLACED` (409) and a Workset with a queued or
running session is `RECORD_BUSY` (409).

More attention copies than the Workset member limit is `TOO_MANY_CANDIDATES`
(400) and nothing is replaced; a ledger without attention copies is
`NO_ATTENTION_COPIES` (409). This operation leaves ledger rows unchanged.
The next Intake run re-evaluates the copies the user fixed.

## Ignoring

Ignoring deletes rows and remembers nothing; a copy that still exists is never
enrolled again.

- `DELETE …/intake/copies/:copyId` ignores one copy, whatever its state. It is
  idempotent: a copy that has no row, belongs to another library or does not exist
  answers 204 as well.
- `DELETE …/intake/copies?state=attention` and `?state=pending` ignore every row
  of that state and answer `{"ignored": n}`, `n` being the rows removed (0 when
  there were none, which is not an error). A missing or other `state` is
  `INVALID_ARGUMENT` (400).

## Enrollment

Rows are written by the scan merge, inside the merge transaction, never by these
routes. A copy is enrolled as `pending` only when all of these hold, judged
against the library's bindings as they were before the merge:

- the library has at least one intake switch on and the copy's creation time is
  later than `intake_enabled_at` ([intake switches](libraries.md#intake-switches));
- the copy was created by this merge: its directory was not bound before, so a
  same-path rebind to another work is not new;
- its work had no copy in this library before the merge. A rename or move of a
  directory inside the library (old binding removed, new one created for the same
  work) and a second copy of a work already in the library are therefore not
  enrolled, while two new copies of a work absent before the scan are both
  enrolled.

A rolled-back merge enrolls nothing. Rows committed before a later scan failure
remain in the ledger. Unbinding a copy or deleting its library removes the row.
A rename Preen performs keeps the copy id, so its row survives.

## Automation Run

The backend requests Intake after a successful manual Library Scan (including
a Full Rescan), even when it enrolled no new copies. A successful Automatic Scan
requests Intake only if its merge enrolled at least one new copy. Both release
the scan admission slot first. Failed or canceled scans never request Intake.

A background run requires an enabled [intake switch](libraries.md#intake-switches)
and an unfinished copy. With no candidates the previous summary and Workset stay
unchanged. A library's first scan cannot enroll copies, so enabling Intake just
after it finishes cannot start a run. The run replaces the current Workset with
every `pending` and `attention` copy and runs the enabled steps in a fixed order,
`metadata_refresh` then `rename`. Each step plans its operation, executes only the
members the plan judged able to proceed, and judges every member. A copy stops at
the first step that does not pass it, the others go on. A copy the user ignores
while the run is working is not executed by a later part of the run, and the
settlement never recreates its row. The ledger is settled
from the verdicts: a copy that passed every enabled step loses its row, a copy
that needs the user becomes `attention` with the `step` it stopped at and its
`reason_code`, and a copy that must be retried stays `pending` with the reason
recorded. Settings are the common settings of the operations; automation adds no
mode of its own.

Before the `rename` step plans, the copies that did not pass an earlier step of
the run are saved as excluded members in the rename operation's own draft (the
common section is untouched), so they take no part in target-name collisions.
Rename plans from the metadata the library already has: with only the rename
switch on, no metadata step runs and a copy without the metadata the template
needs stops with `METADATA_MISSING` (`attention`). A rename block reason such as
`TARGET_EXISTS`, `TARGET_COLLISION` or `NAME_TOO_LONG` is `attention`; a folder
that is missing, not a directory or unbound (`SOURCE_MISSING`,
`SOURCE_NOT_DIRECTORY`, `WORK_UNBOUND`) or that changed after planning
(`INPUT_CHANGED`) is retried by the next run and stays `pending`. A rename keeps
the copy id, so the settlement finds its row at the new path.

Renaming is refused while a cover delivery under a renamed folder is pending
(`COVER_DELIVERY_PENDING`, [rename tasks](tasks.md)). The run therefore starts the
rename execution only after every cover delivery its metadata execution queued has
ended (`succeeded`, `skipped`, `failed` or `canceled`; a failed cover does not
stop a rename), and shows `phase: waiting_covers` meanwhile. If the admission
still refuses with `COVER_DELIVERY_PENDING`, for example because the user retried
the covers meanwhile, the run is `stopped` and the copies it had not judged go back to `pending`.

A run is refused, never queued. The copies stay in the ledger and the refusal is
the latest run (`result: refused`, `reason_code`):

| `reason_code` | Meaning |
| --- | --- |
| `RECORD_BUSY` | the current Workset has a queued or running planning or execution session |
| `RECORD_COVERS_PENDING` | an execution of the current Workset still has pending or running cover deliveries |
| `RECORD_REPLACED` | the user replaced the Workset while the run was starting |
| `TOO_MANY_CANDIDATES` | the unfinished copies exceed the Workset member limit; ignore some or process them by hand |

The busy checks run in the transaction that replaces the Workset, against the
record that transaction reads, because the replacement cancels the old record's
cover deliveries. A scan that finds a run already in flight starts none; that
refusal is not stored, because the stored run is the one in flight.

`result` is `running`, `succeeded`, `refused`, `stopped`, `failed` or `interrupted`.
A run is `stopped` when the user replaced the Workset mid-run
(`WORKSET_NOT_FOUND`, `VERSION_CONFLICT`, `PLAN_NOT_EXECUTABLE`), the rename
execution was refused for pending covers (`COVER_DELIVERY_PENDING`), the planning
session was canceled (`GENERATION_CANCELED`) or the process shut down
(`SHUTDOWN`); `failed` when planning or execution could not proceed (the Workset
error code, or `GENERATION_FAILED`). A stopped or failed run settles the copies it had
already judged as usual, including the plan verdicts of the step that failed; every other copy still in the ledger goes back to
`pending` with `step` and `reason_code` cleared, so an old `attention` reason is
not shown for a copy the run never judged (they count as `deferred`). A run that
was refused changes no row. Nothing resumes after a restart, and a run still
`running` at startup becomes `interrupted`; because a run settles the ledger in one
transaction at its end, an interrupted run settled nothing, so that library's
`attention` rows go back to `pending` with `step` and `reason_code` cleared, the
same rule as a stopped run. A copy the user ignored while the run was in flight is
not settled and is not counted in `passed`, `attention` or `deferred`. While `running`, `step`
(`metadata_refresh` or `rename`), `phase` (`planning`, `executing` or
`waiting_covers`) and `done`/`total` (members planned or executed so far, or
cover deliveries ended and queued while waiting) show the progress; once it ended
`passed`, `attention` and `deferred` count how its copies were settled and
`finished_at` is set. `workset_id` is the Workset the run built.
Only the latest run per library is kept.

The [media facts stream](works.md#background-media-facts-notifications)
signals `intake_run` after the initial `running` summary is saved, when a saved
summary first records or changes `workset_id` after Workset replacement, and
after the terminal summary is saved (including `refused`). Other progress
updates, failed or skipped writes and refusals while another run is in flight
send no signal. Use the library ID to reread this ledger's `run` and the
library's current Workset.
