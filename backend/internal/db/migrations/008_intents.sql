-- +goose Up
-- +goose StatementBegin

CREATE TABLE IF NOT EXISTS intents (
    name        text PRIMARY KEY,
    source      smallint NOT NULL,
    description text NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS intent_aliases (
    alias  text PRIMARY KEY,
    intent text NOT NULL REFERENCES intents(name) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS intent_items (
    id       bigserial PRIMARY KEY,
    intent   text NOT NULL REFERENCES intents(name) ON DELETE CASCADE,
    query    text NOT NULL,
    qty      numeric(10,3),
    unit     text,
    position int NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_intent_items_intent
    ON intent_items (intent, position);

CREATE INDEX IF NOT EXISTS idx_intent_aliases_intent
    ON intent_aliases (intent);

CREATE TABLE IF NOT EXISTS intent_misses (
    prompt        text PRIMARY KEY,
    hits          bigint      NOT NULL DEFAULT 1,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS intent_misses;
DROP TABLE IF EXISTS intent_items;
DROP TABLE IF EXISTS intent_aliases;
DROP TABLE IF EXISTS intents;
-- +goose StatementEnd
