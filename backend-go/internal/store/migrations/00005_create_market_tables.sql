-- +goose Up
-- market_snapshot: at most one row (id = 1), the latest snapshot for the market
-- widgets (architecture schema table, D-044). Written only by the dev demo seed
-- until the owner picks a market-data provider (D-052). payload holds indices,
-- tickers and market_open; store/market.go is the only code that encodes or
-- decodes it and validates it both ways (finite numbers, direction vs sign).
CREATE TABLE market_snapshot (
    id          smallint    PRIMARY KEY,
    payload     jsonb       NOT NULL,
    snapshot_at timestamptz NOT NULL,
    CONSTRAINT ck_market_snapshot_single_row CHECK (id = 1)
);

-- sector_performance: the sector heatmap, read in position order. Nothing writes
-- it in production until a provider exists (D-052); v1 filled it only through
-- POST /webhooks/sector-performance, which v2 drops (D-047). The checks keep
-- v1's _finite rule and project-context's "direction must not contradict the
-- sign of change_pct" in the database; neutral may carry any small change.
-- top_article_id has no foreign key, as in the architecture (DW-50).
CREATE TABLE sector_performance (
    sector_name    text             PRIMARY KEY,
    change_pct     double precision NOT NULL,
    direction      text             NOT NULL,
    top_article_id text             NULL,
    updated_at     timestamptz      NOT NULL,
    position       integer          NOT NULL,
    CONSTRAINT ck_sector_performance_direction CHECK (direction IN ('positive', 'negative', 'neutral')),
    CONSTRAINT ck_sector_performance_change_pct_finite CHECK (change_pct NOT IN ('NaN', 'Infinity', '-Infinity')),
    CONSTRAINT ck_sector_performance_direction_sign CHECK (
        (direction <> 'positive' OR change_pct >= 0) AND (direction <> 'negative' OR change_pct <= 0)
    )
);

-- +goose Down
DROP TABLE sector_performance;
DROP TABLE market_snapshot;
