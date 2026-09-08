-- +goose Up
-- +goose StatementBegin

-- Stock as batches, not as a number.
--
-- `products.stock` is a single integer, and it was enough for a grocery
-- assistant answering "есть ли рис". It cannot answer the question the founder
-- actually asked — "что горит по сроку годности" — because expiry is not a
-- property of a product. The same serum sits on the shelf in two deliveries
-- with two different dates, and the one expiring in March is a markdown while
-- the one expiring in December is not.
--
-- So stock is batches, and `products.stock` becomes a cached sum maintained
-- from them. Keeping the old column alive means none of the inherited search
-- code has to change; keeping it *derived* means it cannot drift.
CREATE TABLE inventory_batches (
    id          bigserial PRIMARY KEY,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    product_id  bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,

    -- Where this batch came from. Null for opening balances and for stock that
    -- predates the system — which is most of it on day one, and pretending
    -- otherwise would put invented purchase prices into margin calculations.
    supplier_id bigint REFERENCES suppliers(id) ON DELETE SET NULL,

    qty_received integer NOT NULL CHECK (qty_received >= 0),
    qty_on_hand  integer NOT NULL CHECK (qty_on_hand >= 0),

    -- What this batch actually cost, not what the supplier charges today.
    -- Margin on a sale is measured against the batch it came out of.
    unit_cost   numeric(12,2),

    received_at date NOT NULL DEFAULT CURRENT_DATE,
    expiry_date date,

    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT batch_on_hand_le_received CHECK (qty_on_hand <= qty_received)
);

-- Consumption is FEFO — first expired, first out — so the ordering index is
-- the one the picking query runs on.
CREATE INDEX idx_batches_fefo
    ON inventory_batches (product_id, expiry_date NULLS LAST)
    WHERE qty_on_hand > 0;

-- "Что горит" scans by date across the whole tenant, not per product.
CREATE INDEX idx_batches_expiring
    ON inventory_batches (tenant_id, expiry_date)
    WHERE qty_on_hand > 0 AND expiry_date IS NOT NULL;

CREATE INDEX idx_batches_supplier ON inventory_batches (supplier_id);

-- Keep products.stock as the sum of live batches.
--
-- A trigger rather than application code because there are already two write
-- paths into stock (the catalogue sync and the assistant) and there will be a
-- third (goods receipt). The invariant belongs where every path must pass.
CREATE FUNCTION refresh_product_stock() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    target bigint := COALESCE(NEW.product_id, OLD.product_id);
BEGIN
    UPDATE products p
       SET stock = COALESCE((
               SELECT SUM(b.qty_on_hand)
                 FROM inventory_batches b
                WHERE b.product_id = target
           ), 0)
     WHERE p.id = target;
    RETURN NULL;
END;
$$;

CREATE TRIGGER trg_batches_refresh_stock
    AFTER INSERT OR UPDATE OF qty_on_hand OR DELETE ON inventory_batches
    FOR EACH ROW EXECUTE FUNCTION refresh_product_stock();

-- Receipts: what was actually sold, to whom, when.
--
-- Partitioned by month from the start. Eighteen months of a five-shop chain is
-- a few million lines, which a single table survives; the reason to partition
-- is not size but the access pattern. Every forecast query reads one window of
-- months and every retention job drops the oldest, and both are pruning and
-- partition-drop rather than index scans and mass DELETE.
CREATE TABLE receipts (
    id          bigint GENERATED ALWAYS AS IDENTITY,
    tenant_id   bigint NOT NULL,
    source      smallint NOT NULL,

    -- Pseudonymous. A repeat-purchase model needs to know that the same person
    -- came back; it does not need to know who they are. Whatever maps this to
    -- a real customer lives outside this table.
    customer_ref text,

    sold_at     timestamptz NOT NULL,
    total       numeric(14,2) NOT NULL DEFAULT 0,

    created_at  timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (id, sold_at)
) PARTITION BY RANGE (sold_at);

CREATE INDEX idx_receipts_tenant_time ON receipts (tenant_id, sold_at DESC);
CREATE INDEX idx_receipts_customer    ON receipts (customer_ref, sold_at DESC)
    WHERE customer_ref IS NOT NULL;

CREATE TABLE receipt_lines (
    id          bigint GENERATED ALWAYS AS IDENTITY,
    receipt_id  bigint NOT NULL,
    sold_at     timestamptz NOT NULL,

    tenant_id   bigint NOT NULL,
    product_id  bigint NOT NULL,

    qty         integer NOT NULL CHECK (qty > 0),
    unit_price  numeric(12,2) NOT NULL,

    -- Cost at the moment of sale, copied from the batch. Denormalised on
    -- purpose: margin history must not change when a supplier reprices.
    unit_cost   numeric(12,2),

    PRIMARY KEY (id, sold_at)
) PARTITION BY RANGE (sold_at);

CREATE INDEX idx_receipt_lines_product ON receipt_lines (product_id, sold_at DESC);
CREATE INDEX idx_receipt_lines_receipt ON receipt_lines (receipt_id);

-- Partition management.
--
-- Called by the worker on every tick and by the synthetic generator before it
-- writes. Idempotent: creating a partition that exists is a no-op, so nothing
-- has to remember whether it ran.
CREATE FUNCTION ensure_sales_partitions(from_month date, to_month date)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    m     date := date_trunc('month', from_month)::date;
    stop  date := date_trunc('month', to_month)::date;
    nxt   date;
BEGIN
    WHILE m <= stop LOOP
        nxt := (m + interval '1 month')::date;

        EXECUTE format(
            'CREATE TABLE IF NOT EXISTS receipts_%s PARTITION OF receipts
               FOR VALUES FROM (%L) TO (%L)',
            to_char(m, 'YYYY_MM'), m, nxt);

        EXECUTE format(
            'CREATE TABLE IF NOT EXISTS receipt_lines_%s PARTITION OF receipt_lines
               FOR VALUES FROM (%L) TO (%L)',
            to_char(m, 'YYYY_MM'), m, nxt);

        m := nxt;
    END LOOP;
END;
$$;

-- Daily demand per product: the series every forecast reads.
--
-- Derived from receipt_lines, but stored rather than computed on the fly. The
-- forecaster reads eighteen months per product across thousands of products,
-- and re-aggregating millions of lines for each of them is the difference
-- between a nightly job that finishes and one that does not.
--
-- The zero rows matter as much as the sales. A day with no sale of a lipstick
-- is evidence about demand; leaving it out turns an intermittent series into a
-- dense one and makes every average wrong.
CREATE TABLE sales_daily (
    tenant_id  bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    product_id bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    day        date   NOT NULL,

    qty        integer NOT NULL DEFAULT 0,
    revenue    numeric(14,2) NOT NULL DEFAULT 0,
    cost       numeric(14,2) NOT NULL DEFAULT 0,

    -- Was the product actually buyable that day? A zero on a day when the
    -- shelf was empty is not zero demand, it is censored demand, and a
    -- forecaster that cannot tell them apart learns to order less of exactly
    -- the things that keep selling out.
    was_in_stock boolean NOT NULL DEFAULT true,

    PRIMARY KEY (product_id, day)
);

CREATE INDEX idx_sales_daily_tenant_day ON sales_daily (tenant_id, day);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS sales_daily;
DROP FUNCTION IF EXISTS ensure_sales_partitions(date, date);
DROP TABLE IF EXISTS receipt_lines;
DROP TABLE IF EXISTS receipts;
DROP TRIGGER IF EXISTS trg_batches_refresh_stock ON inventory_batches;
DROP FUNCTION IF EXISTS refresh_product_stock();
DROP TABLE IF EXISTS inventory_batches;
-- +goose StatementEnd
