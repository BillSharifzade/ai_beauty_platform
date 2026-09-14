-- +goose Up
-- +goose StatementBegin

-- One card per good, written for the assistant to read.
--
-- The products table is the shop's row: name, price, stock, the shop's own
-- free-text kind, a description and an INCI list. Everything the chat used to
-- know about a product it derived from the name at request time, and that is
-- how «тоник» became a tinted foundation and «сыворотка для лица» a hair serum.
-- The description, the one field that says who a product is for, was read by
-- nobody.
--
-- This table is that reading, done once per good rather than per request.
-- Keyed by ext_id rather than product id because the four stores of the chain
-- carry the same 11,032 goods with different stock; one card serves them all.
-- Every column is a closed vocabulary or a short Russian sentence, so the
-- planner, the resolver and the consultant can match on it without guessing,
-- and a person can read a row and see why a product was picked.
CREATE TABLE IF NOT EXISTS product_profiles (
    ext_id        text        PRIMARY KEY,

    -- Where on the shelf: skincare, bodycare, haircare, makeup, fragrance,
    -- hygiene, kids, home, tools, other.
    domain        text        NOT NULL DEFAULT '',
    -- What part of a person it goes on: face, eyes, lips, body, hands, feet,
    -- hair, scalp, nails, oral, intimate, home, any.
    area          text        NOT NULL DEFAULT '',
    -- What kind of thing it is, in the buyer's words, singular: «гель для
    -- умывания», «тоник», «сыворотка», «крем». The area is not repeated here.
    kind          text        NOT NULL DEFAULT '',
    -- Its place in a routine: cleanse, tone, exfoliate, treat, moisturise,
    -- eyes, lips, mask, protect, or none for everything that is not face care.
    step          text        NOT NULL DEFAULT 'none',

    -- Only the skin types the product is made for. Empty means "any", and it
    -- is empty far more often than not; a card listing all five says nothing.
    skin_types    text[]      NOT NULL DEFAULT '{}',
    -- What it addresses, from the closed list in internal/profile.
    concerns      text[]      NOT NULL DEFAULT '{}',
    -- Key actives as [{"inci": "Niacinamide", "ru": "ниацинамид"}].
    actives       jsonb       NOT NULL DEFAULT '[]',

    texture       text        NOT NULL DEFAULT '',
    spf           smallint    NOT NULL DEFAULT 0,
    usage_time    text        NOT NULL DEFAULT 'any',
    strong        boolean     NOT NULL DEFAULT false,
    is_decorative boolean     NOT NULL DEFAULT false,
    for_whom      text        NOT NULL DEFAULT 'any',

    -- Short promises in Russian: «матирует», «сужает поры».
    claims        text[]      NOT NULL DEFAULT '{}',
    -- One or two plain sentences a consultant would say about it.
    summary       text        NOT NULL DEFAULT '',

    -- The card as one searchable, embeddable text, rendered by
    -- internal/profile from the columns above so every card reads the same.
    card_text     text        NOT NULL DEFAULT '',
    card_tsv      tsvector    GENERATED ALWAYS AS (to_tsvector('russian', card_text)) STORED,
    embedding     vector(1536),

    -- How much the source text supported the card, 0..1.
    confidence    real        NOT NULL DEFAULT 0,
    -- md5 of the fields the card was read from; a changed description is
    -- re-read, an unchanged one is not.
    source_hash   text        NOT NULL,
    model         text        NOT NULL DEFAULT '',
    profiled_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_product_profiles_step     ON product_profiles (step, area);
CREATE INDEX IF NOT EXISTS idx_product_profiles_kind     ON product_profiles (kind);
CREATE INDEX IF NOT EXISTS idx_product_profiles_concerns ON product_profiles USING gin (concerns);
CREATE INDEX IF NOT EXISTS idx_product_profiles_tsv      ON product_profiles USING gin (card_tsv);
CREATE INDEX IF NOT EXISTS idx_product_profiles_vec      ON product_profiles USING hnsw (embedding vector_cosine_ops);

-- The join the resolver makes on every position.
CREATE INDEX IF NOT EXISTS idx_products_ext_id ON products (ext_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_products_ext_id;
DROP TABLE IF EXISTS product_profiles;
-- +goose StatementEnd
