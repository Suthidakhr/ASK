-- +goose Up
-- themes: one row per theme of a clustering run (architecture schema table,
-- D-039, D-044). Each successful run supersedes the previous active set
-- (superseded_at); a theme is archived when superseded or when its newest
-- article is 48 h old or more (FR-T04, decided at read time by service.Themes).
-- article_count, last_article_at and created_at are computed by the server, never
-- taken from the model, so created_at has no database default. model and
-- prompt_version are set by the themes job (D-097); every other column is NOT NULL.
CREATE TABLE themes (
    theme_id          text        PRIMARY KEY,
    name              text        NOT NULL,
    description       text        NOT NULL,
    overall_sentiment text        NOT NULL,
    article_count     integer     NOT NULL,
    last_article_at   timestamptz NOT NULL,
    created_at        timestamptz NOT NULL,
    superseded_at     timestamptz NULL,
    run_date          date        NOT NULL,
    model             text        NULL,
    prompt_version    text        NULL,
    CONSTRAINT ck_themes_overall_sentiment CHECK (overall_sentiment IN ('bullish', 'bearish', 'neutral'))
);

-- theme_articles: the constituents of a theme. Removed with the theme
-- (housekeeping) or with the article (news retention purge), D-044.
CREATE TABLE theme_articles (
    theme_id text NOT NULL REFERENCES themes (theme_id) ON DELETE CASCADE,
    news_id  text NOT NULL REFERENCES news_items (id) ON DELETE CASCADE,
    PRIMARY KEY (theme_id, news_id)
);

-- +goose Down
DROP TABLE theme_articles;
DROP TABLE themes;
