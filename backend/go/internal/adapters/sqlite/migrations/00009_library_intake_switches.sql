-- +goose Up
-- Per-library intake automation switches (ADR 0021); mirrors schema.sql.
ALTER TABLE libraries ADD COLUMN intake_metadata_refresh INTEGER NOT NULL DEFAULT 0 CHECK (intake_metadata_refresh IN (0, 1));
ALTER TABLE libraries ADD COLUMN intake_rename INTEGER NOT NULL DEFAULT 0 CHECK (intake_rename IN (0, 1));
ALTER TABLE libraries ADD COLUMN intake_enabled_at TEXT;
