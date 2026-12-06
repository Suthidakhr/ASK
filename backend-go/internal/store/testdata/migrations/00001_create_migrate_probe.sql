-- Test-only migration: proves the runner, its lock and idempotency (migrate_integration_test.go).
-- +goose Up
CREATE TABLE migrate_probe (id int PRIMARY KEY);

-- +goose Down
DROP TABLE migrate_probe;
