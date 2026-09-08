-- +goose Up
-- +goose StatementBegin

-- What the catalogue knows about a product, beyond its name.
--
-- Until now a product was a string. Everything the assistant decided about it
-- was decided by matching that string, which works exactly as long as the shop
-- writes names the way the buyer speaks. "Порошок стиральный Файз шт" and a
-- request for "горчичный порошок" share their only noun, and no amount of
-- cleverness applied to the two strings can tell you that one is detergent and
-- the other is a spice. That has to be read once, when the product arrives,
-- and stored.
--
-- The reading is done by a model in the worker, not at request time: it is the
-- same answer for every buyer, it costs money, and doing it once per product
-- instead of once per request is the difference between cents and a bill.

CREATE EXTENSION IF NOT EXISTS vector;

-- The controlled vocabulary of what kinds of thing this catalogue sells.
--
-- A model asked to name a product's kind with no constraints invents a new one
-- for every product — that is how the concept table ended up with three names
-- for a rug and four for rice. So the enrichment picks from this table, and may
-- only propose a new entry, which is then created once and reused by every
-- later batch.
CREATE TABLE product_types (
    name        text PRIMARY KEY,
    domain      text NOT NULL,
    description text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE product_types IS
    'Kinds of thing sold, as a closed vocabulary the enrichment chooses from.';

ALTER TABLE products
    -- What kind of thing this is: "рис", "порошок", "масло". The noun a person
    -- would use, in the singular.
    ADD COLUMN product_type text REFERENCES product_types(name) ON DELETE SET NULL,

    -- What narrows it: "стиральный", "подсолнечное", "круглозёрный". This is
    -- the axis the catalogue never had, and the one every false positive in
    -- this system turned on.
    ADD COLUMN qualifiers text[] NOT NULL DEFAULT '{}',

    ADD COLUMN brand text,

    -- Which shelf of the world this belongs to. A grocery sells both food and
    -- detergent, so this cannot be read off the shop.
    ADD COLUMN domain text,

    -- The product as a sentence, built from the structure above and stripped of
    -- brand and pack size. It is what gets embedded: "Порошок стиральный Барака
    -- упаковка 5 шт" carries two words of signal and four of noise.
    ADD COLUMN canonical text,

    ADD COLUMN embedding vector(1536),

    -- md5 of the name the structure was read from. A sync that leaves a name
    -- unchanged costs nothing; one that changes it re-reads only that product.
    ADD COLUMN enrich_hash text,
    ADD COLUMN enriched_at timestamptz;

CREATE INDEX idx_products_type
    ON products (source, product_type)
    WHERE deleted_at IS NULL;

CREATE INDEX idx_products_qualifiers
    ON products USING gin (qualifiers);

CREATE INDEX idx_products_domain
    ON products (source, domain)
    WHERE deleted_at IS NULL;

-- Cosine, because the embeddings are normalised and direction is the whole
-- signal; magnitude carries nothing here.
CREATE INDEX idx_products_embedding
    ON products USING hnsw (embedding vector_cosine_ops);

-- The worker's work queue: what still has to be read.
CREATE INDEX idx_products_unenriched
    ON products (source, id)
    WHERE enrich_hash IS NULL AND deleted_at IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS idx_products_unenriched;
DROP INDEX IF EXISTS idx_products_embedding;
DROP INDEX IF EXISTS idx_products_domain;
DROP INDEX IF EXISTS idx_products_qualifiers;
DROP INDEX IF EXISTS idx_products_type;

ALTER TABLE products
    DROP COLUMN IF EXISTS enriched_at,
    DROP COLUMN IF EXISTS enrich_hash,
    DROP COLUMN IF EXISTS embedding,
    DROP COLUMN IF EXISTS canonical,
    DROP COLUMN IF EXISTS domain,
    DROP COLUMN IF EXISTS brand,
    DROP COLUMN IF EXISTS qualifiers,
    DROP COLUMN IF EXISTS product_type;

DROP TABLE IF EXISTS product_types;

-- +goose StatementEnd
