-- +goose Up
-- ai_analyses: at most one analysis per article, removed with it (D-044).
-- Webhook-sourced rows have no model/prompt_version (D-047, D-096).
CREATE TABLE ai_analyses (
    news_id              text        PRIMARY KEY REFERENCES news_items (id) ON DELETE CASCADE,
    summary              text        NOT NULL,
    affected_sectors     text[]      NOT NULL,
    affected_stocks      text[]      NOT NULL,
    sentiment            text        NOT NULL,
    analysis_at          timestamptz NOT NULL,
    source               text        NOT NULL,
    model                text        NULL,
    prompt_version       text        NULL,
    input_truncated      boolean     NOT NULL DEFAULT false,
    input_original_chars integer     NULL,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_ai_analyses_sentiment CHECK (sentiment IN ('bullish', 'bearish', 'neutral')),
    CONSTRAINT ck_ai_analyses_affected_sectors_max CHECK (cardinality(affected_sectors) <= 3),
    CONSTRAINT ck_ai_analyses_affected_stocks_max CHECK (cardinality(affected_stocks) <= 5),
    CONSTRAINT ck_ai_analyses_source CHECK (source IN ('worker', 'webhook')),
    CONSTRAINT ck_ai_analyses_model_prompt_version CHECK (source = 'webhook' OR (model IS NOT NULL AND prompt_version IS NOT NULL))
);

-- +goose Down
DROP TABLE ai_analyses;
