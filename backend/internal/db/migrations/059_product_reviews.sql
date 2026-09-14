-- +goose Up
-- +goose StatementBegin

-- What buyers say about a product after buying it: a star rating, a few
-- lines, photos. One review per person per good (ext_id — every store's row
-- of the same product shares it, like the guide). Only people who bought the
-- product may write one; the check is made at write time from confirmed
-- lists and the till's receipts.
CREATE TABLE IF NOT EXISTS product_reviews (
    id         bigserial PRIMARY KEY,
    ext_id     text NOT NULL,
    user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    rating     smallint NOT NULL CHECK (rating BETWEEN 1 AND 5),
    body       text NOT NULL DEFAULT '',
    photos     jsonb NOT NULL DEFAULT '[]',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (ext_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_product_reviews_ext ON product_reviews (ext_id, created_at DESC);

-- The reviews as the assistant reads them: a count, an average, the star
-- histogram and one short summary sentence, recomputed when a review is
-- written and read as one line per product into the consultant's fact
-- sheet and the chooser's candidate list. Prompts never carry raw reviews,
-- so a product with three hundred of them costs the same as one with three.
CREATE TABLE IF NOT EXISTS product_review_digests (
    ext_id     text PRIMARY KEY,
    count      integer NOT NULL DEFAULT 0,
    avg        numeric(3,2) NOT NULL DEFAULT 0,
    stars      integer[] NOT NULL DEFAULT '{0,0,0,0,0}',
    summary    text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS product_review_digests;
DROP TABLE IF EXISTS product_reviews;
-- +goose StatementEnd
