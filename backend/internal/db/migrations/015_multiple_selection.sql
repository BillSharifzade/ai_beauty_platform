-- +goose Up
-- +goose StatementBegin

CREATE TABLE cart_item_products (
    id         bigserial PRIMARY KEY,
    item_id    bigint NOT NULL REFERENCES cart_items(id) ON DELETE CASCADE,
    product_id bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    price      numeric(12,2) NOT NULL DEFAULT 0,
    qty        integer NOT NULL DEFAULT 1 CHECK (qty > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (item_id, product_id)
);

CREATE INDEX idx_cart_item_products_item ON cart_item_products (item_id, id);

INSERT INTO cart_item_products (item_id, product_id, price, qty)
SELECT id, product_id, price, qty
FROM cart_items
WHERE product_id IS NOT NULL;

ALTER TABLE cart_items DROP COLUMN product_id;
ALTER TABLE cart_items DROP COLUMN price;
ALTER TABLE cart_items DROP COLUMN qty;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE cart_items ADD COLUMN product_id bigint REFERENCES products(id) ON DELETE SET NULL;
ALTER TABLE cart_items ADD COLUMN price numeric(12,2) NOT NULL DEFAULT 0;
ALTER TABLE cart_items ADD COLUMN qty integer NOT NULL DEFAULT 1;
DROP TABLE IF EXISTS cart_item_products;
-- +goose StatementEnd
