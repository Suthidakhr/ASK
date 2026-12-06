-- +goose Up
-- stock_impacts must be a JSON array: the read path decodes it as a list, so
-- any other shape would turn the whole feed into a 500 (DW-39, D-229). The Go
-- writers already write arrays; the constraint keeps every future writer honest.
ALTER TABLE news_items
    ADD CONSTRAINT ck_news_items_stock_impacts_array CHECK (jsonb_typeof(stock_impacts) = 'array');

-- +goose Down
ALTER TABLE news_items DROP CONSTRAINT ck_news_items_stock_impacts_array;
