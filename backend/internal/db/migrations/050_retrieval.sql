-- +goose Up
-- +goose StatementBegin

-- A trigram index over the brand, beside the one 045 already keeps over the
-- name: the retriever matches a buyer's spelling of a brand by similarity
-- rather than by equality.
CREATE INDEX IF NOT EXISTS idx_products_brand_trgm
    ON products USING gin (coalesce(brand, '') gin_trgm_ops);

-- What a person photographed, kept for the conversation that follows.
--
-- The photo card lives on the client; the server used to forget the reading
-- the moment it answered, so «а этот товар у вас есть?» one message later
-- had nothing to refer to. One row per recognition, newest wins, read back
-- into the consultant's facts for a few hours.
CREATE TABLE IF NOT EXISTS photo_readings (
    id         bigserial   PRIMARY KEY,
    user_id    bigint      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_id bigint,
    source_id  smallint,
    reading    jsonb       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_photo_readings_user
    ON photo_readings (user_id, created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS photo_readings;
DROP INDEX IF EXISTS idx_products_brand_trgm;
-- +goose StatementEnd
