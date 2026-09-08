-- +goose Up
-- +goose StatementBegin

-- The shop's own trading, as it exports it.
--
-- Two tables that hold real numbers next to a simulated world, and keep the
-- two apart on purpose. online_orders is the e-commerce order log: one row
-- per order with what the shop's back office says about it — when, how much,
-- delivery or pickup, points spent, the status word, and whether it ended in
-- a sale. real_sku_sales is the monthly ABC: what each product sold online in
-- a month, joined to our catalogue by the shop's own product id where the
-- name could be matched. Neither carries a foreign key to the tenant or to
-- products: the simulator rebuilds both on every load, and the real numbers
-- have to survive that. Tenant and source are kept by code, products by the
-- shop's ext_id, and the joins are made at read time.

CREATE TABLE online_orders (
    id            bigserial PRIMARY KEY,
    tenant_code   text NOT NULL,
    month         date NOT NULL,
    ext_id        text NOT NULL,
    -- CL-0001: stable within one export only; the shop re-numbers by spend.
    customer_ref  text NOT NULL,
    customer_name text NOT NULL DEFAULT '',
    placed_at     timestamptz NOT NULL,
    total         numeric(12,2) NOT NULL,
    points_used   numeric(10,2) NOT NULL DEFAULT 0,
    delivery      text NOT NULL,            -- delivery | pickup
    pickup_point  text NOT NULL DEFAULT '',
    source_code   text,                     -- our store, when the pickup point is one
    status        text NOT NULL,            -- the shop's own word
    outcome       text NOT NULL,            -- completed | cancelled | open
    imported_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_code, ext_id)
);

CREATE INDEX idx_online_orders_month ON online_orders (tenant_code, month, placed_at);

CREATE TABLE real_sku_sales (
    id          bigserial PRIMARY KEY,
    tenant_code text NOT NULL,
    month       date NOT NULL,
    source_code text NOT NULL,
    ext_id      text,                       -- the shop's product id, when the name matched
    name        text NOT NULL,              -- as printed in the report
    brand       text NOT NULL DEFAULT '',
    units       int NOT NULL,
    revenue     numeric(12,2) NOT NULL,
    avg_price   numeric(12,2),
    orders      int NOT NULL DEFAULT 0,
    packaging   boolean NOT NULL DEFAULT false,
    UNIQUE (tenant_code, month, source_code, name)
);

CREATE INDEX idx_real_sku_sales_month ON real_sku_sales (tenant_code, month, units DESC);

-- Points are one currency: jars returned and purchases made both credit it.
ALTER TABLE refresh_ledger DROP CONSTRAINT refresh_ledger_kind_check;
ALTER TABLE refresh_ledger
    ADD CONSTRAINT refresh_ledger_kind_check
    CHECK (kind IN ('return', 'redeem', 'adjust', 'purchase'));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM refresh_ledger WHERE kind = 'purchase';
ALTER TABLE refresh_ledger DROP CONSTRAINT refresh_ledger_kind_check;
ALTER TABLE refresh_ledger
    ADD CONSTRAINT refresh_ledger_kind_check
    CHECK (kind IN ('return', 'redeem', 'adjust'));
DROP TABLE IF EXISTS real_sku_sales;
DROP TABLE IF EXISTS online_orders;
-- +goose StatementEnd
