-- +goose Up
-- +goose StatementBegin

ALTER TABLE chat_messages
    ADD COLUMN cart_id bigint REFERENCES carts(id) ON DELETE SET NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE chat_messages DROP COLUMN cart_id;
-- +goose StatementEnd
