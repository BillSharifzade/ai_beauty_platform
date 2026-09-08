-- +goose Up
-- +goose StatementBegin

-- What the real catalogue says that the synthetic one never had to.
--
-- Until now every product in this database was invented by cmd/synth, and the
-- columns were exactly the fields the generator chose to invent. hbshop.tj —
-- Hayat Beauty's own shop, whose catalogue replaces the invented one — says
-- more about each item than that, and the extra is worth keeping rather than
-- flattening into the name:
--
--   description   the shop's own paragraph about the product. The consultant
--                 answers «а что это за средство» off this rather than off a
--                 name and a type, which is the difference between reading the
--                 box and guessing from its label.
--   images        every photograph, not only the first. The card shows one;
--                 a gallery is a frontend change away, and the URLs cost
--                 nothing to keep.
--   old_price     what the shop charged before its own discount. Price stays
--                 what is charged now — every pass that prices a basket reads
--                 it — and this is the number a card can strike through.
--   good_ref      the shop's product id, which groups variants: thirty shades
--                 of one lipstick are thirty rows here and one good there.
--                 It is what «другие оттенки» will be answered from.
--   shade_hex     the swatch behind a shade name, for the card.
--   brand_country where the brand is from, which buyers ask about constantly
--                 («это корейское?») and which no name carries.
--   listed_on     when the shop first listed the item. A product listed six
--                 weeks ago has six weeks of history however long the chain
--                 has traded, and this is the honest start of its series.
--
-- All nullable or defaulted, so a catalogue that arrives without them — the
-- synthetic one, a CSV — writes exactly what it always wrote.

ALTER TABLE products
    ADD COLUMN IF NOT EXISTS description   text,
    ADD COLUMN IF NOT EXISTS images        text[] NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS old_price     numeric(12,2),
    ADD COLUMN IF NOT EXISTS good_ref      text,
    ADD COLUMN IF NOT EXISTS shade_hex     text,
    ADD COLUMN IF NOT EXISTS brand_country text,
    ADD COLUMN IF NOT EXISTS listed_on     date;

-- Variants of one good are looked up together: «покажи другие оттенки» is a
-- query by good_ref within a shop.
CREATE INDEX IF NOT EXISTS idx_products_good_ref
    ON products (source, good_ref)
    WHERE good_ref IS NOT NULL AND deleted_at IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_products_good_ref;
ALTER TABLE products
    DROP COLUMN IF EXISTS description,
    DROP COLUMN IF EXISTS images,
    DROP COLUMN IF EXISTS old_price,
    DROP COLUMN IF EXISTS good_ref,
    DROP COLUMN IF EXISTS shade_hex,
    DROP COLUMN IF EXISTS brand_country,
    DROP COLUMN IF EXISTS listed_on;
-- +goose StatementEnd
