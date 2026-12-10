-- +goose Up
-- Intake Ledger (ADR 0021); mirrors schema.sql.
CREATE TABLE intake_ledger (
    copy_id TEXT PRIMARY KEY REFERENCES work_copies(id) ON DELETE CASCADE,
    library_id TEXT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    state TEXT NOT NULL CHECK (state IN ('pending', 'attention')),
    step TEXT,
    reason_code TEXT,
    updated_at TEXT NOT NULL
) STRICT;
CREATE INDEX idx_intake_ledger_library ON intake_ledger(library_id, state);
