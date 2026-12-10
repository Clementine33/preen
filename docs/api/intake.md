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
| DELETE | `/api/v1/libraries/:id/intake/copies/:copyId` | yes | 204 | — |
| DELETE | `/api/v1/libraries/:id/intake/copies?state=pending\|attention` | yes | 200 | [intakeIgnoreResponse](schema/intakeIgnoreResponse.json) |

An unknown library is 404 `LIBRARY_NOT_FOUND` on every route.

## Reading

`pending` and `attention` count the library's rows by state, whatever the page.
`items` is one page of the `attention` rows ([intakeLedgerItemResponse](schema/intakeLedgerItemResponse.json)):
`copy_id`, `work_code`, the copy's library-relative directory `rel_path`, the
`step` it stopped at (`metadata_refresh` or `rename`) and the `reason_code`;
`step` and `reason_code` are `null` while no run has recorded them. `updated_at`
is when the row last changed.

`limit` and `page` follow the work listing: an absent `limit` is 50 and a
supplied one an integer 1–200, an absent `page` is the first and a supplied one
an integer of at least 1, anything else is `INVALID_PAGE` (400). A page past the
end answers empty `items` with the same counts. Rows are ordered by `rel_path`
then `copy_id`, so consecutive pages of an unchanged ledger neither repeat nor
skip a row.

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

A failed or cancelled scan merges nothing and enrolls nothing. A row is deleted
with its copy: unbinding it in a later scan or deleting the library removes it. A rename Preen performs keeps the copy id,
so its row survives.
