-- +goose Up
-- +goose StatementBegin

ALTER TABLE cart_items
    RENAME COLUMN qty TO requested_qty;

ALTER TABLE cart_items
    RENAME COLUMN unit TO requested_unit;

ALTER TABLE cart_items
    ADD COLUMN qty integer NOT NULL DEFAULT 1 CHECK (qty > 0);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE cart_items DROP COLUMN IF EXISTS qty;
ALTER TABLE cart_items RENAME COLUMN requested_unit TO unit;
ALTER TABLE cart_items RENAME COLUMN requested_qty TO qty;
-- +goose StatementEnd
