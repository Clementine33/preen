-- +goose Up
-- Preview Snapshots (ADR 0012): DLsite static data kept by Source Previews, also
-- for numbers that are not works. Expired rows go with the next write.
CREATE TABLE source_preview_snapshots (
    rj TEXT NOT NULL,
    locale TEXT NOT NULL,
    snapshot_json TEXT NOT NULL,
    fetched_at TEXT NOT NULL,
    PRIMARY KEY (rj, locale)
) STRICT;
