-- +goose Up
-- Latest intake run summary per library (ADR 0021); mirrors schema.sql.
CREATE TABLE intake_run (
    library_id TEXT PRIMARY KEY REFERENCES libraries(id) ON DELETE CASCADE,
    result TEXT NOT NULL CHECK (result IN ('running', 'succeeded', 'refused', 'stopped', 'failed', 'interrupted')),
    reason_code TEXT NOT NULL DEFAULT '',
    workset_id TEXT NOT NULL DEFAULT '',
    step TEXT NOT NULL DEFAULT '',
    phase TEXT NOT NULL DEFAULT '',
    done INTEGER NOT NULL DEFAULT 0,
    total INTEGER NOT NULL DEFAULT 0,
    passed INTEGER NOT NULL DEFAULT 0,
    attention INTEGER NOT NULL DEFAULT 0,
    deferred INTEGER NOT NULL DEFAULT 0,
    started_at TEXT NOT NULL,
    finished_at TEXT
) STRICT;
