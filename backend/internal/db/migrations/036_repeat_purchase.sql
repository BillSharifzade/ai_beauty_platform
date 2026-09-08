-- +goose Up
-- +goose StatementBegin

-- The bridge between a person and a till roll.
--
-- receipts.customer_ref is deliberately pseudonymous (migration 027) and has
-- no foreign key: the sales history arrives from five shops' cash registers
-- and knows nothing about anyone who ever logged into the assistant. Until
-- something says "this account is that shopper", every repeat-purchase fact
-- the shop already owns is unreachable from the chat.
--
-- Nullable because most accounts will never be matched — an account with no
-- till history is the normal case, not a broken one. Unique because two
-- accounts claiming the same shopper would double-count that shopper's
-- cadence and, worse, would show one person's purchases to another.
ALTER TABLE users ADD COLUMN customer_ref text;

CREATE UNIQUE INDEX idx_users_customer_ref
    ON users (customer_ref)
    WHERE customer_ref IS NOT NULL;

-- What the statistics concluded about one shopper and one product.
--
-- Stored rather than computed per request. The estimate reads eighteen months
-- of receipt lines across every customer of the chain, which is a nightly job;
-- the chat that shows it has a buyer waiting on a spinner.
--
-- No history is kept. A prediction is a statement about today made from all
-- the evidence there is, so yesterday's is not a second opinion — it is the
-- same opinion with less data. One row per (tenant, customer, product), and
-- the nightly pass overwrites it.
CREATE TABLE repeat_predictions (
    tenant_id    bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    customer_ref text   NOT NULL,
    product_id   bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,

    last_bought  date NOT NULL,

    -- How many separate days this shopper bought this product. Two is the
    -- minimum that yields an interval at all, and it is kept on the row
    -- because it is the honest denominator behind `confidence` — a nudge that
    -- says "обычно раз в пять недель" off a single observed gap is a different
    -- claim from one off nine, and the screen showing it should be able to say
    -- which.
    purchases    int  NOT NULL,

    median_interval_days int NOT NULL,

    -- Median absolute deviation of the intervals, in days. Spread, not
    -- standard deviation: one holiday stock-up in an otherwise steady series
    -- moves a standard deviation enough to mute a good prediction, and moves
    -- a median deviation not at all.
    spread_days  int NOT NULL,

    expected_on  date NOT NULL,
    confidence   real NOT NULL CHECK (confidence >= 0 AND confidence <= 1),

    computed_at  timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (tenant_id, customer_ref, product_id)
);

-- The retention dashboard sorts the whole tenant by how overdue a purchase is.
CREATE INDEX idx_repeat_predictions_due
    ON repeat_predictions (tenant_id, expected_on);

-- The chat asks the opposite question: everything due for one shopper.
CREATE INDEX idx_repeat_predictions_customer
    ON repeat_predictions (customer_ref, expected_on);

-- What has already been said out loud, so it is not said twice.
--
-- The assistant starting a conversation is a message the buyer did not ask
-- for. That is tolerable once per due cycle and intolerable every time they
-- open the app, so the fact that it happened has to outlive the request that
-- sent it. Idempotence lives here rather than in the worker's memory for the
-- same reason the digest's does: memory does not survive a restart.
CREATE TABLE repeat_nudges (
    id         bigserial PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    product_id bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,

    -- Which chat it landed in. Null once that chat is deleted; the nudge still
    -- counts as sent, because the buyer still read it.
    session_id bigint REFERENCES chat_sessions(id) ON DELETE SET NULL,

    -- The date the prediction was for, kept beside the date it was sent. The
    -- gap between the two is how late the reminder was, which is the only way
    -- to tell a nudge that worked from one that arrived after the shopper had
    -- already run out.
    expected_on date NOT NULL,
    nudged_on   date NOT NULL DEFAULT CURRENT_DATE,

    created_at  timestamptz NOT NULL DEFAULT now(),

    -- Belt and braces against a double-clicked page: the same product cannot
    -- be mentioned to the same person twice on the same day even if two
    -- requests race. The real rule — once per due cycle — is a query, because
    -- it depends on when they last bought.
    UNIQUE (user_id, product_id, nudged_on)
);

CREATE INDEX idx_repeat_nudges_user ON repeat_nudges (user_id, nudged_on DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS repeat_nudges;
DROP TABLE IF EXISTS repeat_predictions;
DROP INDEX IF EXISTS idx_users_customer_ref;
ALTER TABLE users DROP COLUMN IF EXISTS customer_ref;

-- +goose StatementEnd
