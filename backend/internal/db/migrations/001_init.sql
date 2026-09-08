-- +goose Up
-- +goose StatementBegin

CREATE TABLE IF NOT EXISTS raw_yovar (
    id         bigint PRIMARY KEY,
    name       text          NOT NULL,
    price      numeric(12,2) NOT NULL DEFAULT 0,
    stock      integer       NOT NULL DEFAULT 0,
    updated_at timestamptz   NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS raw_dustipharma (
    id         bigint PRIMARY KEY,
    name       text          NOT NULL,
    price      numeric(12,2) NOT NULL DEFAULT 0,
    stock      integer       NOT NULL DEFAULT 0,
    updated_at timestamptz   NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS product_enrichment (
    source     smallint NOT NULL,
    ext_id     bigint   NOT NULL,
    tags       text[]   NOT NULL DEFAULT '{}',
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source, ext_id)
);

CREATE TABLE IF NOT EXISTS search_misses (
    source        smallint    NOT NULL,
    term          text        NOT NULL,
    hits          bigint      NOT NULL DEFAULT 1,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source, term)
);

CREATE OR REPLACE VIEW products_v AS
    SELECT 1::smallint AS source,
           r.id         AS ext_id,
           r.name,
           r.price,
           r.stock,
           COALESCE(e.tags, '{}') AS tags
    FROM raw_yovar r
    LEFT JOIN product_enrichment e ON e.source = 1 AND e.ext_id = r.id
UNION ALL
    SELECT 2::smallint,
           r.id,
           r.name,
           r.price,
           r.stock,
           COALESCE(e.tags, '{}')
    FROM raw_dustipharma r
    LEFT JOIN product_enrichment e ON e.source = 2 AND e.ext_id = r.id;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP VIEW IF EXISTS products_v;
DROP TABLE IF EXISTS search_misses;
DROP TABLE IF EXISTS product_enrichment;
DROP TABLE IF EXISTS raw_dustipharma;
DROP TABLE IF EXISTS raw_yovar;
-- +goose StatementEnd
