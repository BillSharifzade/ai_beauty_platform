-- +goose Up
-- +goose StatementBegin

DROP FUNCTION IF EXISTS enrich_tag_by_neighbours(smallint, int, int, real);
DROP FUNCTION IF EXISTS enrich_apply_rules(smallint);
DROP VIEW IF EXISTS products_v;
DROP TABLE IF EXISTS product_enrichment;
DROP TABLE IF EXISTS raw_yovar;
DROP TABLE IF EXISTS raw_dustipharma;

DROP TABLE IF EXISTS intent_items;
DROP TABLE IF EXISTS intent_aliases;
DROP TABLE IF EXISTS intents;

CREATE TABLE products (
    id         bigserial PRIMARY KEY,
    source     smallint      NOT NULL,
    ext_id     text          NOT NULL,
    name       text          NOT NULL,
    price      numeric(12,2) NOT NULL DEFAULT 0,
    stock      integer       NOT NULL DEFAULT 0,

    is_rx      boolean       NOT NULL DEFAULT false,

    tags       text[]        NOT NULL DEFAULT '{}',
    tags_origin text         NOT NULL DEFAULT 'rule',

    deleted_at timestamptz,
    synced_at  timestamptz   NOT NULL DEFAULT now(),

    UNIQUE (source, ext_id)
);

CREATE INDEX idx_products_name_fts
    ON products USING gin (to_tsvector('russian', name));

CREATE INDEX idx_products_name_trgm
    ON products USING gin (name gin_trgm_ops);

CREATE INDEX idx_products_core_trgm
    ON products USING gin (product_core(name) gin_trgm_ops);

CREATE INDEX idx_products_tags
    ON products USING gin (tags);

CREATE INDEX idx_products_available
    ON products (source, stock)
    WHERE deleted_at IS NULL;

CREATE TABLE prompt_cache (
    prompt      text PRIMARY KEY,
    source      smallint NOT NULL,
    items       jsonb    NOT NULL,
    model       text     NOT NULL,
    hits        bigint   NOT NULL DEFAULT 1,
    created_at  timestamptz NOT NULL DEFAULT now(),
    last_hit_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_prompt_cache_hits
    ON prompt_cache (hits DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS prompt_cache;
DROP TABLE IF EXISTS products;
-- +goose StatementEnd
