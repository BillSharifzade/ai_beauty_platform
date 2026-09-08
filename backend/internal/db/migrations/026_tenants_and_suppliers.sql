-- +goose Up
-- +goose StatementBegin

-- The shop chain, as an owner of data.
--
-- Until now the closest thing to a tenant was `sources`: one catalogue, one
-- connection, one set of products. That was enough while the only question was
-- "whose shelf is this product on". It stops being enough the moment the
-- system spends money, because a purchase order belongs to a business and not
-- to a catalogue — one chain can have five sources (a Postgres export per
-- city) and exactly one budget.
--
-- So tenants sit above sources rather than replacing them. Nothing in the
-- inherited twenty-four migrations has to move: `products.source` still means
-- what it always meant, and the tenant is reached through the source.
CREATE TABLE tenants (
    id          bigserial PRIMARY KEY,
    code        text NOT NULL UNIQUE,
    name        text NOT NULL,

    -- Every money column in this schema is in this currency. Storing it per
    -- tenant rather than as a constant is not future-proofing: the first
    -- customer prices in TJS, and any second one will not.
    currency    char(3) NOT NULL DEFAULT 'TJS',

    -- IANA name. The daily digest fires at 08:00 for the founder, and the
    -- founder is not in UTC.
    timezone    text NOT NULL DEFAULT 'Asia/Dushanbe',

    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE sources
    ADD COLUMN tenant_id bigint REFERENCES tenants(id) ON DELETE CASCADE;

CREATE INDEX idx_sources_tenant ON sources (tenant_id);

-- Who sells to the shop.
--
-- Note what is here and what is not. Lead time and reliability are here,
-- because they are the two numbers that decide *when* to reorder rather than
-- *what*: a supplier who takes three weeks and delivers late a third of the
-- time needs the order raised earlier than one who ships on Tuesday. Neither
-- number is guessed — both are measured from the order history in 029, and
-- seeded from the contract only until there is history to replace them.
CREATE TABLE suppliers (
    id          bigserial PRIMARY KEY,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,

    code        text NOT NULL,
    name        text NOT NULL,

    -- How an order reaches them. 'email' and 'telegram' in v0; the outbox in
    -- 030 dispatches by this value, so a new channel is a new adapter and not
    -- a schema change.
    channel     text NOT NULL DEFAULT 'email',
    channel_ref text NOT NULL DEFAULT '',

    -- Working days between an order being sent and stock arriving. The median
    -- of observed deliveries once there are five; the contract number before.
    lead_time_days integer NOT NULL DEFAULT 14 CHECK (lead_time_days >= 0),

    -- Standard deviation of that lead time, in days. This is the number that
    -- sizes the safety stock: a supplier who is *reliably* slow needs a bigger
    -- lead time, one who is *unpredictably* slow needs a bigger buffer, and
    -- collapsing the two is how shops end up simultaneously overstocked and
    -- out of the thing they wanted.
    lead_time_stddev_days numeric(6,2) NOT NULL DEFAULT 3 CHECK (lead_time_stddev_days >= 0),

    -- Share of orders delivered complete and on time, 0..1. Measured.
    reliability numeric(4,3) NOT NULL DEFAULT 0.9
        CHECK (reliability >= 0 AND reliability <= 1),

    -- Below this the supplier will not ship at all, so a "correct" order of
    -- 300 somoni to a supplier with a 1000 minimum is not an order.
    min_order_amount numeric(14,2) NOT NULL DEFAULT 0,

    -- Autopilot will not send to a paused supplier. The founder's off switch
    -- for one relationship without stopping the whole system.
    is_active   boolean NOT NULL DEFAULT true,

    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),

    UNIQUE (tenant_id, code)
);

CREATE INDEX idx_suppliers_tenant_active ON suppliers (tenant_id) WHERE is_active;

-- What a given supplier charges for a given product.
--
-- This table is why the autopilot can exist at all. Retail price is visible in
-- any catalogue; purchase price is known only to the shop, and margin — the
-- thing the founder asked the agent to judge profitability by — is the
-- difference. Without a row here, a product is not orderable, and the honest
-- answer to "закажи ещё" is "я не знаю, почём".
CREATE TABLE supplier_offers (
    id           bigserial PRIMARY KEY,
    supplier_id  bigint NOT NULL REFERENCES suppliers(id) ON DELETE CASCADE,
    product_id   bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,

    purchase_price numeric(12,2) NOT NULL CHECK (purchase_price >= 0),

    -- Minimum order quantity and the size of one case. An order of 7 units
    -- from a supplier shipping cases of 12 is rounded up to 12, and the
    -- rounding is part of the profitability calculation, not applied after it.
    moq        integer NOT NULL DEFAULT 1 CHECK (moq >= 1),
    pack_size  integer NOT NULL DEFAULT 1 CHECK (pack_size >= 1),

    -- A supplier can be temporarily out of a line themselves.
    is_available boolean NOT NULL DEFAULT true,

    valid_from timestamptz NOT NULL DEFAULT now(),
    valid_to   timestamptz,

    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- The dominant read is "for this product, who can supply it and at what price",
-- run once per candidate line while building an order.
CREATE INDEX idx_supplier_offers_product
    ON supplier_offers (product_id, purchase_price)
    WHERE is_available;

CREATE INDEX idx_supplier_offers_supplier ON supplier_offers (supplier_id);

-- One live offer per supplier/product pair. Historical rows are closed by
-- setting valid_to rather than deleted, because a purchase order made last
-- month must still be explainable at the price it was made at.
CREATE UNIQUE INDEX idx_supplier_offers_live
    ON supplier_offers (supplier_id, product_id)
    WHERE valid_to IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS supplier_offers;
DROP TABLE IF EXISTS suppliers;
ALTER TABLE sources DROP COLUMN IF EXISTS tenant_id;
DROP TABLE IF EXISTS tenants;
-- +goose StatementEnd
