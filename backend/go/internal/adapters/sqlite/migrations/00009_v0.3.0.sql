-- +goose Up
-- Every schema change from v0.2.x to v0.3.0; mirrors schema.sql.

-- Library settings: intake automation switches (ADR 0021), then remote storage
-- and automatic scans (ADR 0022). Everything starts off for existing libraries.
ALTER TABLE libraries ADD COLUMN intake_metadata_refresh INTEGER NOT NULL DEFAULT 0 CHECK (intake_metadata_refresh IN (0, 1));
ALTER TABLE libraries ADD COLUMN intake_rename INTEGER NOT NULL DEFAULT 0 CHECK (intake_rename IN (0, 1));
ALTER TABLE libraries ADD COLUMN intake_enabled_at TEXT;
ALTER TABLE libraries ADD COLUMN remote INTEGER NOT NULL DEFAULT 0 CHECK (remote IN (0, 1));
ALTER TABLE libraries ADD COLUMN auto_scan INTEGER NOT NULL DEFAULT 0 CHECK (auto_scan IN (0, 1));

-- Intake Ledger (ADR 0021).
CREATE TABLE intake_ledger (
    copy_id TEXT PRIMARY KEY REFERENCES work_copies(id) ON DELETE CASCADE,
    library_id TEXT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    state TEXT NOT NULL CHECK (state IN ('pending', 'attention')),
    step TEXT,
    reason_code TEXT,
    updated_at TEXT NOT NULL
) STRICT;
CREATE INDEX idx_intake_ledger_library ON intake_ledger(library_id, state);

-- Latest intake run summary per library (ADR 0021).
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

-- Whether the source has a page for a declared edition (ADR 0009); existing rows stay unknown.
ALTER TABLE work_language_editions ADD COLUMN listed INTEGER CHECK (listed IN (0, 1));

-- Preview Snapshots (ADR 0012): DLsite static data kept by Source Previews, also
-- for numbers that are not works. Expired rows go with the next write.
CREATE TABLE source_preview_snapshots (
    rj TEXT NOT NULL,
    locale TEXT NOT NULL,
    snapshot_json TEXT NOT NULL,
    fetched_at TEXT NOT NULL,
    PRIMARY KEY (rj, locale)
) STRICT;

-- Static facts survive independently of a report's dynamic fetch time.
CREATE TABLE edition_evidence (
    subject_rj TEXT PRIMARY KEY,
    language TEXT,
    first_rj TEXT,
    first_language TEXT,
    problem TEXT,
    unknown_slot INTEGER NOT NULL CHECK (unknown_slot IN (0, 1)),
    source TEXT NOT NULL CHECK (source IN ('dlsite','asmr_one')),
    fetched_at TEXT NOT NULL,
    CHECK ((first_rj IS NULL) = (first_language IS NULL)),
    CHECK (first_rj IS NULL OR (language IS NOT NULL AND problem IS NULL))
) STRICT;
CREATE INDEX idx_edition_evidence_first ON edition_evidence(first_rj);

ALTER TABLE work_translations ADD COLUMN edition_language TEXT;
ALTER TABLE works ADD COLUMN title_language TEXT;
