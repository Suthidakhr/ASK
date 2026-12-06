# Migrations

goose SQL migrations, embedded into the binary (`internal/store/migrate.go`) and applied over `DATABASE_URL_DIRECT` under a Postgres session advisory lock — at startup when `MIGRATE_ON_START=true` (the default), or with `ask migrate up`. sqlc also reads this folder as the schema (`sqlc.yaml`).

- File name: `NNNNN_<verb>_<object>.sql`, e.g. `00001_create_news_items.sql`; versions are contiguous from 1. A unit test (`TestEmbeddedMigrationFileNames` in `store_test.go`) fails on any other file name, because goose silently ignores a file without a numeric prefix.
- Each file has `-- +goose Up` and a working `-- +goose Down` (an integration test runs up → down to 0 → up).
- Never edit a migration that has been applied anywhere; add a new one.
- Names: indexes `idx_<table>_<cols>`, unique `uq_<table>_<cols>`, checks `ck_<table>_<rule>`.
