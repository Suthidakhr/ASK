-- Test-only migration: a second step, so "up twice" and concurrent ups have more than one migration to race on.
-- +goose Up
ALTER TABLE migrate_probe ADD COLUMN note text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE migrate_probe DROP COLUMN note;
