-- +goose Up
-- +goose StatementBegin

-- The second autopilot: the one that gives money away instead of spending it.
--
-- Procurement decides what to buy; this decides what to discount, and the two
-- are the same shape of problem read from opposite ends. A batch that will not
-- sell before its date is a loss that has already happened — the only open
-- question is whether the shop recovers seventy percent of it at a discount or
-- nothing at all in a bin. So the envelope is the same envelope: a mode, a
-- ceiling on how deep one decision may cut, a monthly frame on the total, and a
-- shadow period in which every decision is recorded and none of it reaches a
-- price tag.
--
-- The asymmetry from the procurement agent is deliberate and runs the other
-- way. There, doing nothing is safe and spending is the risk. Here, doing
-- nothing is the loss and the risk is discounting stock that would have sold at
-- full price anyway — which is why the frame is on the discount VALUE and not
-- on the number of positions.

CREATE TYPE markdown_status AS ENUM (
    'shadow',     -- decided and recorded, no price tag moved. The default.
    'active',     -- the buyer sees the lower price
    'cancelled',  -- withdrawn by a human or by the mode going off
    'expired'     -- the date passed; kept for the record
);

CREATE TABLE markdowns (
    id         bigserial PRIMARY KEY,
    tenant_id  bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,

    -- The batch, not the product. Two deliveries of the same serum sit on the
    -- same shelf with different dates, and only one of them is a markdown.
    --
    -- Unique because a batch has one price at a time. It is also the whole of
    -- the idempotency story: the pass runs daily against a shortage that is
    -- still a shortage tomorrow, and the second run must move the existing
    -- decision rather than stack a second discount on top of it.
    batch_id   bigint NOT NULL REFERENCES inventory_batches(id) ON DELETE CASCADE,
    product_id bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,

    discount_pct smallint NOT NULL CHECK (discount_pct > 0 AND discount_pct <= 90),

    status     markdown_status NOT NULL DEFAULT 'shadow',

    starts_on  date NOT NULL DEFAULT CURRENT_DATE,

    -- Normally the batch's own expiry date. A discount that outlives the reason
    -- for it is a permanent price cut nobody decided to make.
    ends_on    date NOT NULL,

    -- The decision's passport: on-hand, the daily rate it was measured
    -- against, the seasonal factor over the remaining window, expected sales to
    -- the date, the surplus that follows, the value at risk and which urgency
    -- tier produced the percentage.
    --
    -- Same contract as purchase_order_lines.reason: written by code, retold by
    -- a model, never authored by one. It is also what the buyer-facing sentence
    -- is checked against — «срок годности до 12.11» has to be a fact somebody
    -- can look up.
    reason     jsonb NOT NULL DEFAULT '{}'::jsonb,

    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),

    UNIQUE (batch_id)
);

-- The price lookup: given a product, is anything on its shelf discounted right
-- now. Runs on every candidate query, so it is a partial index over the few
-- hundred live rows rather than the whole history.
CREATE INDEX idx_markdowns_live ON markdowns (product_id, ends_on)
    WHERE status = 'active';

-- The admin screen's query: this tenant's decisions, newest first.
CREATE INDEX idx_markdowns_tenant ON markdowns (tenant_id, status, ends_on);

COMMENT ON TABLE markdowns IS
    'Expiry-driven discounts. Shadow until the tenant says otherwise.';

-- The markdown half of the envelope.
--
-- Three fields rather than a second policy table: the envelope is one object in
-- the founder's head and splitting it across two tables would make "покажи
-- рамку" a join.
ALTER TABLE autopilot_policies
    -- 'off' has no equivalent in autopilot_mode — procurement's 'paused' is a
    -- brake a human pulled, whereas 'off' here means the feature was never
    -- wanted. Text with a check rather than a fourth enum value, so widening it
    -- later is one migration instead of two.
    ADD COLUMN markdown_mode text NOT NULL DEFAULT 'shadow'
        CHECK (markdown_mode IN ('off', 'shadow', 'active')),

    -- How deep one decision may cut. The tier table proposes; this caps.
    ADD COLUMN max_markdown_pct smallint NOT NULL DEFAULT 30
        CHECK (max_markdown_pct >= 0 AND max_markdown_pct <= 90),

    -- The month's frame, measured in revenue given up: unit price × units on
    -- hand × percent, summed over every markdown the month has issued. Not in
    -- positions — ten percent off a hundred lipsticks and thirty percent off
    -- one imported serum are not the same decision, and a frame that counted
    -- them alike would stop the cheap one and wave the expensive one through.
    ADD COLUMN markdown_monthly_budget numeric(14,2) NOT NULL DEFAULT 0
        CHECK (markdown_monthly_budget >= 0);

-- The month's markdown ledger, alongside the purchasing one.
--
-- Two columns on the existing period row rather than a second table. The row is
-- already the thing that gets locked for the length of a decision, both agents
-- want exactly that lock, and a separate table would mean two locks taken in an
-- order somebody eventually gets wrong.
--
-- `markdown_committed` differs from `committed` in kind, and the difference is
-- worth stating because the column names do not. A purchase commitment is a
-- FLOW: money promised to a supplier accumulates and never comes back. A
-- markdown is a LEVEL: the same batch is re-evaluated every day, and adding
-- today's decision to yesterday's would report a month's worth of discount on
-- one bottle. So the markdown engine recomputes this column from the markdowns
-- table on every pass rather than incrementing it.
ALTER TABLE autopilot_budget_periods
    ADD COLUMN markdown_budget    numeric(14,2) NOT NULL DEFAULT 0,
    ADD COLUMN markdown_committed numeric(14,2) NOT NULL DEFAULT 0
        CHECK (markdown_committed >= 0);

-- What a buyer actually pays, per product.
--
-- FEFO: the batch that goes off first is the batch that leaves the shelf first,
-- so its discount is the price on the till. Ties broken by the deeper cut,
-- because two live markdowns on one product can only happen through a hand
-- edit and the buyer should not lose that argument.
CREATE VIEW product_markdowns AS
SELECT DISTINCT ON (m.product_id)
       m.product_id,
       m.tenant_id,
       m.batch_id,
       m.discount_pct,
       m.ends_on
  FROM markdowns m
  JOIN inventory_batches b ON b.id = m.batch_id
 WHERE m.status = 'active'
   AND m.starts_on <= CURRENT_DATE
   AND m.ends_on   >= CURRENT_DATE
   AND b.qty_on_hand > 0
 ORDER BY m.product_id, m.ends_on, m.discount_pct DESC;

COMMENT ON VIEW product_markdowns IS
    'The live expiry discount per product, FEFO. The price a buyer is quoted.';

-- The seasonal shape, stored instead of rebuilt.
--
-- `internal/forecast` estimates one 366-day curve per product category from
-- eighteen months of pooled sales — seventeen seconds of the database's
-- attention, which is fine on a six-hourly job and absurd on a page load. But
-- the curve is exactly what "сколько успеет продаться до 12 ноября" needs: a
-- rate per day is not enough when the window ahead contains 8 March and the
-- window it was measured over did not.
--
-- So the forecaster writes what it estimated, and everything downstream reads
-- it. One row per category, overwritten each run: there is one live opinion
-- about a season, and its history lives in the forecasts it produced.
CREATE TABLE seasonal_indices (
    tenant_id    bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    product_type text   NOT NULL,

    -- 366 multipliers, 1 January at index 0, averaging 1. Stored as an array
    -- rather than 366 rows because it is read and written whole and never
    -- queried by day.
    daily        double precision[] NOT NULL,

    -- Whether a shape was actually estimated or the curve is flat because there
    -- was not enough history to claim one. "No seasonality applied" and
    -- "seasonality applied and came out near 1" are different statements.
    estimated    boolean NOT NULL DEFAULT false,
    history_days integer NOT NULL DEFAULT 0,

    computed_at  timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (tenant_id, product_type),
    CONSTRAINT seasonal_daily_length CHECK (cardinality(daily) = 366)
);

-- Give existing tenants a frame to work inside.
--
-- Three percent of the month's purchasing, in forgone revenue. The number is
-- not precise and does not need to be: the point of the frame is that there is
-- an edge the agent stops at and tells somebody about, and a founder who cares
-- about the exact figure now has a field to type it into.
UPDATE autopilot_policies
   SET markdown_monthly_budget = round(monthly_budget * 0.03, 2)
 WHERE markdown_monthly_budget = 0 AND monthly_budget > 0;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS seasonal_indices;
DROP VIEW IF EXISTS product_markdowns;

ALTER TABLE autopilot_budget_periods
    DROP COLUMN IF EXISTS markdown_committed,
    DROP COLUMN IF EXISTS markdown_budget;

ALTER TABLE autopilot_policies
    DROP COLUMN IF EXISTS markdown_monthly_budget,
    DROP COLUMN IF EXISTS max_markdown_pct,
    DROP COLUMN IF EXISTS markdown_mode;

DROP TABLE IF EXISTS markdowns;
DROP TYPE IF EXISTS markdown_status;

-- +goose StatementEnd
