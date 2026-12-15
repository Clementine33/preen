-- +goose Up
-- Whether the source has a page for a declared edition (ADR 0009); existing rows stay unknown.
ALTER TABLE work_language_editions ADD COLUMN listed INTEGER CHECK (listed IN (0, 1));
