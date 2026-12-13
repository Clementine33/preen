-- +goose Up
-- Library settings for automatic scans (ADR 0022); existing rows take the defaults.
ALTER TABLE libraries ADD COLUMN remote INTEGER NOT NULL DEFAULT 0 CHECK (remote IN (0, 1));
ALTER TABLE libraries ADD COLUMN auto_scan INTEGER NOT NULL DEFAULT 1 CHECK (auto_scan IN (0, 1));
