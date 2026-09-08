-- +goose Up
-- +goose StatementBegin

-- Hayat Refresh: empty containers back to the shop, bonuses back to the buyer.
--
-- Three tables. refresh_returns is one visit to the till with a bag of jars:
-- declared in the app under a code, decided by a person at the counter.
-- refresh_items is what was in the bag, line by line — as declared, then as
-- the counter corrected it. refresh_ledger is the money side: a credit per
-- accepted return, a debit per basket that spent points. The balance is the
-- ledger's sum and nothing else; a balance column would be a second copy of
-- one number, and two copies is how a loyalty programme drifts.

CREATE TYPE refresh_status AS ENUM ('pending', 'accepted', 'rejected', 'cancelled');

CREATE TABLE refresh_returns (
    id          bigserial PRIMARY KEY,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id     bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,

    -- Shown at the counter, typed or scanned by staff. A short code from an
    -- alphabet without 0/O and 1/I, unique across the deployment.
    code        text NOT NULL UNIQUE,
    status      refresh_status NOT NULL DEFAULT 'pending',

    -- The store that took the bag, once one has.
    source      smallint REFERENCES sources(id) ON DELETE SET NULL,

    -- Points as declared (an estimate until decided) and as credited.
    points_expected int NOT NULL DEFAULT 0,
    points          int NOT NULL DEFAULT 0,

    note        text NOT NULL DEFAULT '',
    staff_note  text NOT NULL DEFAULT '',
    decided_by  bigint REFERENCES users(id) ON DELETE SET NULL,
    decided_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_refresh_returns_user  ON refresh_returns (user_id, created_at DESC);
CREATE INDEX idx_refresh_returns_queue ON refresh_returns (tenant_id, status, created_at);

CREATE TABLE refresh_items (
    id           bigserial PRIMARY KEY,
    return_id    bigint NOT NULL REFERENCES refresh_returns(id) ON DELETE CASCADE,
    product_id   bigint REFERENCES products(id) ON DELETE SET NULL,

    -- Kept by value: the catalogue renames and retires products; the record
    -- of what came back must not change with it.
    product_name text NOT NULL DEFAULT '',
    material     text NOT NULL,
    qty          int NOT NULL CHECK (qty > 0),
    points       int NOT NULL DEFAULT 0
);

CREATE INDEX idx_refresh_items_return ON refresh_items (return_id);

CREATE TABLE refresh_ledger (
    id          bigserial PRIMARY KEY,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id     bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    delta       int NOT NULL,
    kind        text NOT NULL CHECK (kind IN ('return', 'redeem', 'adjust')),
    return_id   bigint REFERENCES refresh_returns(id) ON DELETE SET NULL,
    cart_id     bigint REFERENCES carts(id) ON DELETE SET NULL,
    note        text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_refresh_ledger_user ON refresh_ledger (tenant_id, user_id, created_at DESC);
CREATE INDEX idx_refresh_ledger_cart ON refresh_ledger (cart_id) WHERE cart_id IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS refresh_ledger;
DROP TABLE IF EXISTS refresh_items;
DROP TABLE IF EXISTS refresh_returns;
DROP TYPE IF EXISTS refresh_status;
-- +goose StatementEnd
