-- +goose Up
-- +goose StatementBegin

ALTER TABLE cart_items RENAME COLUMN alternatives TO options;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE cart_items RENAME COLUMN options TO alternatives;
-- +goose StatementEnd
