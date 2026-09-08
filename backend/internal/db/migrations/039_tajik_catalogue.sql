-- +goose Up
-- +goose StatementBegin

-- The catalogue in Tajik.
--
-- The assistant already mirrors the language it is written to: the planner, the
-- consultation and the gift note all answer in Tajik when the buyer writes in
-- Tajik. What it could not do was NAME anything in Tajik — every product came
-- out of the catalogue as the Russian string on the price tag, so a Tajik
-- sentence arrived with a Russian noun phrase embedded in the middle of it.
--
-- Two columns, not a translations table, and the reason is the same one 023
-- gave for reading structure once: this is a fixed property of a product, read
-- by a model when the product arrives and never again. A join table would buy
-- a second language we do not have and cost a join on every read we do.
--
-- What is NOT translated is the search index. Retrieval stays Russian
-- end-to-end — the canonical form, the embedding, the trigram indexes, the
-- concept vocabulary — because a half-translated index matches worse than
-- either language alone. These columns are for presentation: what the buyer is
-- told a product is, once retrieval has already found it.
ALTER TABLE products
    -- The product's name in Tajik. NULL means "not read yet", and the prose
    -- falls back to the Russian name — which is what the price tag says and is
    -- never wrong, only untranslated.
    ADD COLUMN name_tg text,

    -- One short phrase saying what it is for, in Tajik: "барои тозакунии рӯй".
    -- The catalogue has no Russian equivalent of this column; the Russian side
    -- carries the same information as product_type plus qualifiers, which do
    -- not read as a sentence in either language. Reading it once, in the
    -- language that needs it, is cheaper than assembling it per request.
    ADD COLUMN purpose_tg text,

    -- md5 of the name the translation was read from, exactly as enrich_hash
    -- works for the structure. A sync that leaves a name alone costs nothing;
    -- one that changes it re-reads only that product.
    ADD COLUMN tg_hash text;

-- The translation queue. Same shape as idx_products_unenriched, and it exists
-- for the same reason: without it the worker scans the whole catalogue on
-- every tick to discover there is nothing to do.
CREATE INDEX idx_products_untranslated
    ON products (source, id)
    WHERE tg_hash IS NULL AND deleted_at IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS idx_products_untranslated;

ALTER TABLE products
    DROP COLUMN IF EXISTS tg_hash,
    DROP COLUMN IF EXISTS purpose_tg,
    DROP COLUMN IF EXISTS name_tg;

-- +goose StatementEnd
