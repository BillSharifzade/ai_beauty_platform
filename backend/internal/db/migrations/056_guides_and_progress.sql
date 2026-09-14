-- +goose Up
-- +goose StatementBegin

-- How to use a product, written by the shop: text, steps, photos, video.
-- One per good (ext_id), shown on the product in the chat and the cart, on
-- its step in the tracker, and read by the consultant as fact.
CREATE TABLE IF NOT EXISTS product_guides (
    ext_id     text PRIMARY KEY,
    title      text NOT NULL DEFAULT '',
    body       text NOT NULL DEFAULT '',
    steps      jsonb NOT NULL DEFAULT '[]',
    media      jsonb NOT NULL DEFAULT '[]',
    updated_by bigint,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- The monthly narrative of a person's progress, written by the light model
-- over the numbers and kept so the same month reads the same twice.
CREATE TABLE IF NOT EXISTS progress_narratives (
    user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    day        date NOT NULL,
    text       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, day)
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS progress_narratives;
DROP TABLE IF EXISTS product_guides;
-- +goose StatementEnd
