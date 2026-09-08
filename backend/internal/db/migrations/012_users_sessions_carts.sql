-- +goose Up
-- +goose StatementBegin

CREATE TABLE users (
    id            bigserial PRIMARY KEY,
    phone         text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    name          text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE chat_sessions (
    id         bigserial PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title      text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_chat_sessions_user ON chat_sessions (user_id, updated_at DESC);

CREATE TABLE chat_messages (
    id         bigserial PRIMARY KEY,
    session_id bigint NOT NULL REFERENCES chat_sessions(id) ON DELETE CASCADE,
    role       text NOT NULL CHECK (role IN ('user', 'assistant')),
    content    text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_chat_messages_session ON chat_messages (session_id, id);

CREATE TYPE cart_status AS ENUM ('draft', 'confirmed');

CREATE TABLE carts (
    id           bigserial PRIMARY KEY,
    session_id   bigint NOT NULL REFERENCES chat_sessions(id) ON DELETE CASCADE,
    user_id      bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    status       cart_status NOT NULL DEFAULT 'draft',
    confirmed_at timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX idx_carts_one_draft
    ON carts (session_id)
    WHERE status = 'draft';

CREATE INDEX idx_carts_user ON carts (user_id, created_at DESC);

CREATE TABLE cart_items (
    id       bigserial PRIMARY KEY,
    cart_id  bigint NOT NULL REFERENCES carts(id) ON DELETE CASCADE,

    query    text NOT NULL,
    qty      numeric(10,3) NOT NULL DEFAULT 1,
    unit     text NOT NULL DEFAULT 'шт',

    product_id bigint REFERENCES products(id) ON DELETE SET NULL,

    price      numeric(12,2) NOT NULL DEFAULT 0,

    alternatives jsonb NOT NULL DEFAULT '[]',

    position   int NOT NULL DEFAULT 0
);

CREATE INDEX idx_cart_items_cart ON cart_items (cart_id, position, id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS cart_items;
DROP TABLE IF EXISTS carts;
DROP TYPE IF EXISTS cart_status;
DROP TABLE IF EXISTS chat_messages;
DROP TABLE IF EXISTS chat_sessions;
DROP TABLE IF EXISTS users;
-- +goose StatementEnd
