-- +goose Up
-- +goose StatementBegin
ALTER TABLE intent_misses RENAME TO prompt_misses;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE prompt_misses RENAME TO intent_misses;
-- +goose StatementEnd
