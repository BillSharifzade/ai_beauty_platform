-- +goose Up
-- +goose StatementBegin
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE INDEX IF NOT EXISTS idx_raw_yovar_name_fts
    ON raw_yovar USING gin (to_tsvector('russian', name));

CREATE INDEX IF NOT EXISTS idx_raw_dustipharma_name_fts
    ON raw_dustipharma USING gin (to_tsvector('russian', name));

CREATE INDEX IF NOT EXISTS idx_raw_yovar_name_trgm
    ON raw_yovar USING gin (name gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_raw_dustipharma_name_trgm
    ON raw_dustipharma USING gin (name gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_product_enrichment_tags
    ON product_enrichment USING gin (tags);

CREATE INDEX IF NOT EXISTS idx_search_misses_hits
    ON search_misses (source, hits DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_search_misses_hits;
DROP INDEX IF EXISTS idx_product_enrichment_tags;
DROP INDEX IF EXISTS idx_raw_dustipharma_name_trgm;
DROP INDEX IF EXISTS idx_raw_yovar_name_trgm;
DROP INDEX IF EXISTS idx_raw_dustipharma_name_fts;
DROP INDEX IF EXISTS idx_raw_yovar_name_fts;
-- +goose StatementEnd
