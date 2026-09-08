-- +goose Up
-- +goose StatementBegin

-- Where a product's photograph lives.
--
-- A URL rather than the bytes. Product photography arrives from the brand,
-- from the shop's own studio, or from whatever the supplier's feed carries,
-- and all three already live somewhere addressable; copying them into Postgres
-- would put megabytes of JPEG behind a connection pool sized for queries, and
-- every read of a catalogue row would pay for it.
--
-- Nullable, and expected to be null for a long time. A catalogue of nine
-- hundred SKUs is not photographed in an afternoon, so the interface has to
-- look composed without a picture — the fallback is a designed placeholder
-- rather than a broken-image box, and that is a requirement on the front end
-- rather than a reason to delay this column.
ALTER TABLE products
    ADD COLUMN image_url text,

    -- What the picture shows, for a screen reader and for the alt text.
    --
    -- Separate from the product name because they answer different questions:
    -- the name says which product this is, the alt text says what is visible.
    -- "Флакон с пипеткой, тёмное стекло" is not derivable from
    -- "Loya сыворотка ниацинамид 11.8%, 15 мл".
    ADD COLUMN image_alt text;

COMMENT ON COLUMN products.image_url IS
    'Адрес фотографии товара. NULL — норма: каталог фотографируется постепенно.';

-- Indexed on absence, not presence.
--
-- The question anyone asks of this column is "what still needs photographing",
-- and on a catalogue that is mostly unphotographed that is most of the table —
-- so the partial index covers the shrinking side and stays small as the work
-- progresses.
CREATE INDEX idx_products_without_image
    ON products (source, product_type)
    WHERE image_url IS NULL AND deleted_at IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_products_without_image;
ALTER TABLE products
    DROP COLUMN IF EXISTS image_url,
    DROP COLUMN IF EXISTS image_alt;
-- +goose StatementEnd
