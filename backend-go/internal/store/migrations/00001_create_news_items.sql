-- +goose Up
-- news_items: one row per article (architecture schema table, D-044). Columns
-- with a default are NOT NULL too: every one of them is a non-null contract field.
CREATE TABLE news_items (
    id               text        PRIMARY KEY,
    headline         text        NOT NULL,
    summary          text        NOT NULL DEFAULT '',
    source           text        NOT NULL,
    source_url       text        NOT NULL,
    content          text        NOT NULL,
    content_hash     char(64)    NOT NULL,
    category         text        NOT NULL,
    published_at     timestamptz NOT NULL,
    featured         boolean     NOT NULL DEFAULT false,
    stock_impacts    jsonb       NOT NULL DEFAULT '[]',
    created_at       timestamptz NOT NULL DEFAULT now(),
    analysis_tracked boolean     NOT NULL DEFAULT false,
    CONSTRAINT uq_news_items_source_url UNIQUE (source_url),
    CONSTRAINT uq_news_items_content_hash UNIQUE (content_hash),
    CONSTRAINT ck_news_items_source_url CHECK (source_url ~ '^https?://'),
    CONSTRAINT ck_news_items_category CHECK (category IN ('ดอกเบี้ยโลก', 'พลังงาน', 'หุ้นไทย', 'เทคโนโลยี', 'ตลาดโลก'))
);

CREATE INDEX idx_news_items_published_at ON news_items (published_at DESC);
CREATE INDEX idx_news_items_category_published_at ON news_items (category, published_at DESC);

-- +goose Down
DROP TABLE news_items;
