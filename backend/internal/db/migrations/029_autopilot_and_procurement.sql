-- +goose Up
-- +goose StatementBegin

-- The envelope.
--
-- The agent is fully autonomous inside this row and fully stopped outside it.
-- That is the whole safety model, and it is deliberately a table rather than
-- config: it is edited from a Telegram message at 23:00, it must be auditable
-- afterwards, and a config file cannot be either.
--
-- An autopilot without an envelope is not an autopilot. An aircraft's holds
-- course and altitude; it does not decide to fly to Dubai. What makes this one
-- safe is not that it is cautious — it is not — but that the space it is
-- allowed to be reckless in has edges, and the edges are here.
CREATE TYPE autopilot_mode AS ENUM (
    'shadow',  -- decides and records, sends nothing. The default, always.
    'live',    -- sends orders inside the envelope
    'paused'   -- decides nothing. Set by the brake; cleared only by a human.
);

CREATE TABLE autopilot_policies (
    tenant_id   bigint PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,

    mode        autopilot_mode NOT NULL DEFAULT 'shadow',

    -- Money limits. Every one of these is a hard stop, not a warning: crossing
    -- one holds the order and notifies, it never rounds down and proceeds.
    monthly_budget      numeric(14,2) NOT NULL DEFAULT 0 CHECK (monthly_budget >= 0),
    max_order_amount    numeric(14,2) NOT NULL DEFAULT 0 CHECK (max_order_amount >= 0),
    max_supplier_share  numeric(4,3)  NOT NULL DEFAULT 0.5
        CHECK (max_supplier_share > 0 AND max_supplier_share <= 1),

    -- Profitability floor. A line whose margin at the current retail price is
    -- below this is not ordered, however well it sells.
    min_margin_pct      numeric(5,2) NOT NULL DEFAULT 15,

    -- Never buy more than this many days of forecast demand. This is the
    -- overstock brake, and for cosmetics it is also the spoilage brake: stock
    -- covering 400 days of a product with an 18-month shelf life is money that
    -- expires before it sells.
    max_cover_days      integer NOT NULL DEFAULT 90 CHECK (max_cover_days > 0),

    -- Never order stock that would outlive its own batch. Belt and braces with
    -- max_cover_days, because the binding constraint differs by product.
    min_shelf_life_days integer NOT NULL DEFAULT 180,

    -- Cold start. A product the forecaster has seen for fewer than this many
    -- days is held for a human, whatever the envelope allows. On day one the
    -- model has zero confirmed predictions, and autonomy over a model that has
    -- never yet been right is not autonomy, it is a coin toss with a budget.
    min_history_days    integer NOT NULL DEFAULT 60,

    -- Categories and brands the agent must not touch, by product_type and
    -- brand. The founder's scalpel next to the mode's hammer.
    stoplist_types      text[] NOT NULL DEFAULT '{}',
    stoplist_brands     text[] NOT NULL DEFAULT '{}',

    -- Who last changed this, and from where. A Telegram-issued budget rise is
    -- indistinguishable from a web one in its effect, and must not be in its
    -- record.
    updated_by          bigint REFERENCES users(id) ON DELETE SET NULL,
    updated_via         text NOT NULL DEFAULT 'web',
    updated_at          timestamptz NOT NULL DEFAULT now(),
    created_at          timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE autopilot_policies IS
    'The envelope the agent is autonomous inside. Outside it: hold and notify.';

-- The month's money, as a ledger rather than a running total on the policy.
--
-- Two orders assembled concurrently both read the budget, both find room, and
-- both commit — and the month is overspent by the size of the second one. This
-- is not a hypothetical: the worker ticks every minute and can have several
-- suppliers in flight.
--
-- So commitment is a row that is locked (SELECT ... FOR UPDATE) for the whole
-- of the decision, and `committed` moves before the order is sent, not after
-- it is delivered. Money promised is money gone as far as the envelope is
-- concerned.
CREATE TABLE autopilot_budget_periods (
    tenant_id  bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    period     date   NOT NULL,  -- first day of the month

    budget     numeric(14,2) NOT NULL DEFAULT 0,
    committed  numeric(14,2) NOT NULL DEFAULT 0,
    spent      numeric(14,2) NOT NULL DEFAULT 0,

    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (tenant_id, period),
    CONSTRAINT budget_committed_nonneg CHECK (committed >= 0),
    CONSTRAINT budget_spent_nonneg     CHECK (spent >= 0)
);

CREATE TYPE purchase_order_status AS ENUM (
    'draft',       -- being assembled
    'shadow',      -- decided, deliberately not sent: the agent is in shadow mode
    'held',        -- blocked by the envelope, waiting for a human
    'approved',    -- cleared to send
    'sent',        -- handed to the outbox
    'acknowledged',-- supplier confirmed
    'received',    -- goods in, batches created
    'cancelled'
);

CREATE TABLE purchase_orders (
    id          bigserial PRIMARY KEY,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    supplier_id bigint NOT NULL REFERENCES suppliers(id) ON DELETE RESTRICT,

    status      purchase_order_status NOT NULL DEFAULT 'draft',

    -- What tripped, if anything. Null when the order passed cleanly; otherwise
    -- the specific rule, so the notification can say "упёрся в потолок на
    -- поставщика" instead of "требуется подтверждение".
    held_reason text,

    total       numeric(14,2) NOT NULL DEFAULT 0,

    -- The worker runs every minute and the same shortage is still a shortage
    -- on the next tick. Without this key, a slow supplier dispatch means the
    -- same order goes out twice, and the second one is real money.
    --
    -- Derived from (tenant, supplier, the set of lines, the day), so a genuine
    -- second order for the same product tomorrow is a different key.
    idempotency_key text NOT NULL,

    -- The budget period this was committed against, so releasing a cancelled
    -- order returns the money to the right month.
    budget_period date,

    created_at   timestamptz NOT NULL DEFAULT now(),
    approved_at  timestamptz,
    approved_by  bigint REFERENCES users(id) ON DELETE SET NULL,
    sent_at      timestamptz,
    received_at  timestamptz,

    UNIQUE (tenant_id, idempotency_key)
);

CREATE INDEX idx_po_tenant_status ON purchase_orders (tenant_id, status, created_at DESC);
CREATE INDEX idx_po_supplier      ON purchase_orders (supplier_id, created_at DESC);

-- Orders awaiting a human are read constantly by the queue view and are a tiny
-- fraction of the table.
CREATE INDEX idx_po_held ON purchase_orders (tenant_id, created_at DESC)
    WHERE status = 'held';

CREATE TABLE purchase_order_lines (
    id          bigserial PRIMARY KEY,
    order_id    bigint NOT NULL REFERENCES purchase_orders(id) ON DELETE CASCADE,
    product_id  bigint NOT NULL REFERENCES products(id) ON DELETE RESTRICT,

    qty         integer NOT NULL CHECK (qty > 0),
    unit_cost   numeric(12,2) NOT NULL,

    -- The forecast this quantity came out of. A foreign key rather than a copy
    -- of the number, because the report has to be able to show the working,
    -- and the working is the forecast row.
    forecast_id bigint REFERENCES demand_forecasts(id) ON DELETE SET NULL,

    -- The decision's passport: on-hand at the time, reorder point, safety
    -- stock, cover days before and after, expected margin, the pack rounding
    -- that was applied and why the final number is not the raw one.
    --
    -- This is what "почему заказал" is generated from. The language model
    -- retells this object; it does not author it.
    reason      jsonb NOT NULL DEFAULT '{}'::jsonb,

    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_po_lines_order   ON purchase_order_lines (order_id);
CREATE INDEX idx_po_lines_product ON purchase_order_lines (product_id, created_at DESC);

-- Every autonomous act, append-only.
--
-- Not a log file. A log file is for the engineer; this is for the founder
-- asking in March why 24 units of something arrived in January, and for the
-- shadow period, which is nothing more than this table with the sending turned
-- off. Partitioned by month because it only ever grows and is only ever read
-- by recent window.
CREATE TABLE decision_log (
    id          bigint GENERATED ALWAYS AS IDENTITY,
    tenant_id   bigint NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT now(),

    -- 'forecast', 'reorder', 'hold', 'send', 'substitute', 'markdown',
    -- 'policy_change', 'brake', 'alert'.
    kind        text NOT NULL,

    -- 'autopilot' or a user id rendered as text. One column so a query for
    -- "everything that touched this order" does not need a union.
    actor       text NOT NULL DEFAULT 'autopilot',

    subject_type text,
    subject_id   bigint,

    -- The envelope rule that applied, if the act was a hold or a brake.
    rule        text,

    -- Human-readable, written by code, not by a model.
    summary     text NOT NULL DEFAULT '',

    -- Everything else, for reconstruction.
    detail      jsonb NOT NULL DEFAULT '{}'::jsonb,

    PRIMARY KEY (id, occurred_at)
) PARTITION BY RANGE (occurred_at);

CREATE INDEX idx_decision_log_tenant  ON decision_log (tenant_id, occurred_at DESC);
CREATE INDEX idx_decision_log_subject ON decision_log (subject_type, subject_id, occurred_at DESC);
CREATE INDEX idx_decision_log_kind    ON decision_log (tenant_id, kind, occurred_at DESC);

CREATE FUNCTION ensure_decision_log_partitions(from_month date, to_month date)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    m    date := date_trunc('month', from_month)::date;
    stop date := date_trunc('month', to_month)::date;
    nxt  date;
BEGIN
    WHILE m <= stop LOOP
        nxt := (m + interval '1 month')::date;
        EXECUTE format(
            'CREATE TABLE IF NOT EXISTS decision_log_%s PARTITION OF decision_log
               FOR VALUES FROM (%L) TO (%L)',
            to_char(m, 'YYYY_MM'), m, nxt);
        m := nxt;
    END LOOP;
END;
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS ensure_decision_log_partitions(date, date);
DROP TABLE IF EXISTS decision_log;
DROP TABLE IF EXISTS purchase_order_lines;
DROP TABLE IF EXISTS purchase_orders;
DROP TYPE IF EXISTS purchase_order_status;
DROP TABLE IF EXISTS autopilot_budget_periods;
DROP TABLE IF EXISTS autopilot_policies;
DROP TYPE IF EXISTS autopilot_mode;
-- +goose StatementEnd
