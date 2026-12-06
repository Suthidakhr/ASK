-- +goose Up
-- daily_briefs: at most one brief per calendar date. The brief job dates a brief
-- by the Bangkok date of its schedule slot (architecture schema table, D-054); the
-- dev demo seed dates it by the UTC date, as v1 did (D-192). Every contract column
-- is NOT NULL; model and prompt_version are NULL for the demo seed and set by the
-- brief job (D-097).
CREATE TABLE daily_briefs (
    brief_date        date        PRIMARY KEY,
    overall_sentiment text        NOT NULL,
    key_developments  text[]      NOT NULL,
    opportunities     text[]      NOT NULL,
    risks             text[]      NOT NULL,
    generated_at      timestamptz NOT NULL,
    model             text        NULL,
    prompt_version    text        NULL,
    CONSTRAINT ck_daily_briefs_overall_sentiment CHECK (overall_sentiment IN ('bullish', 'bearish', 'neutral')),
    CONSTRAINT ck_daily_briefs_key_developments_count CHECK (cardinality(key_developments) BETWEEN 3 AND 5)
);

-- +goose Down
DROP TABLE daily_briefs;
