-- +goose Up
-- +goose StatementBegin

-- One column that says what a product is, for every query that searches.
--
-- Migration 044 taught the search to read the kind beside the name. The
-- actives were the next thing it could not see: the planner is told to keep
-- an active in the request — «шампунь салициловая кислота» is the most useful
-- form of that request — and on the real catalogue it found nothing, because
-- the invented names used to carry the active and the real ones carry it in
-- the actives column, in Russian, where no query looked. Zero candidates for
-- a request the shop can meet is the position going unresolved.
--
-- Rather than lengthen the expression at every site a third time, the text
-- is now a stored column: the name, the kind and the actives' Russian names,
-- kept in step by the database, indexed once. A query says
-- to_tsvector('russian', p.search_text) and means all three.
--
-- The function is IMMUTABLE because a generated column requires it, and it
-- honestly is: the same three inputs produce the same text.

CREATE OR REPLACE FUNCTION product_search_text(name text, product_type text, actives jsonb)
RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE
AS $fn$
    SELECT name
        || ' ' || coalesce(product_type, '')
        || ' ' || coalesce((
               SELECT string_agg(el->>'ru', ' ')
                 FROM jsonb_array_elements(coalesce(actives, '[]'::jsonb)) el
                WHERE coalesce(el->>'ru', '') <> ''
           ), '')
$fn$;

ALTER TABLE products
    ADD COLUMN IF NOT EXISTS search_text text
    GENERATED ALWAYS AS (product_search_text(name, product_type, actives)) STORED;

CREATE INDEX IF NOT EXISTS idx_products_search_fts
    ON products USING gin (to_tsvector('russian', search_text));

-- The expression index from 044 is superseded by the column's.
DROP INDEX IF EXISTS idx_products_text_fts;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_products_search_fts;
ALTER TABLE products DROP COLUMN IF EXISTS search_text;
DROP FUNCTION IF EXISTS product_search_text(text, text, jsonb);
CREATE INDEX IF NOT EXISTS idx_products_text_fts
    ON products USING gin (to_tsvector('russian', name || ' ' || coalesce(product_type, '')));
-- +goose StatementEnd
