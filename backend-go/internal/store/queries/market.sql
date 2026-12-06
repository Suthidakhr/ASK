-- name: GetMarketSnapshot :one
-- GET /market/snapshot: the single stored snapshot (id = 1), if any.
SELECT payload, snapshot_at
FROM market_snapshot
WHERE id = 1;

-- name: UpsertSeedMarketSnapshot :exec
-- Dev demo seed only (SEED_DEMO_DATA=true): v1 replaced its in-memory snapshot
-- at every start, so a restart refreshes the row. No provider writes it yet
-- (D-052); the provider story decides how the two writers coexist (DW-50).
-- The payload is passed as text: in exec mode pgx would send []byte as bytea.
INSERT INTO market_snapshot (id, payload, snapshot_at)
VALUES (1, sqlc.arg(payload)::text::jsonb, sqlc.arg(snapshot_at))
ON CONFLICT (id) DO UPDATE SET
    payload     = EXCLUDED.payload,
    snapshot_at = EXCLUDED.snapshot_at;

-- name: ListSectorPerformance :many
-- GET /market/sectors: every sector in the order it was written (position);
-- sector_name breaks ties so the order is deterministic. COLLATE "C" (byte =
-- code-point order) makes the tie-break the same on every server: the default
-- collation comes from the database (en_US.utf8 in the local postgres:18 image,
-- possibly C.UTF-8 or another locale on Neon) and orders Thai and mixed-case
-- names differently.
SELECT sector_name, change_pct, direction, top_article_id, updated_at
FROM sector_performance
ORDER BY position, sector_name COLLATE "C";

-- name: InsertSectorPerformance :exec
-- Used only by the integration-test helper until a market-data provider exists
-- (D-052); the provider story may reuse it.
INSERT INTO sector_performance (sector_name, change_pct, direction, top_article_id, updated_at, position)
VALUES (
    sqlc.arg(sector_name), sqlc.arg(change_pct), sqlc.arg(direction),
    sqlc.narg(top_article_id), sqlc.arg(updated_at), sqlc.arg(position)
);
