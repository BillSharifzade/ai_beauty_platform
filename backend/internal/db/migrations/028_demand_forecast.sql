-- +goose Up
-- +goose StatementBegin

-- What the forecaster decided, and enough of its working to be argued with.
--
-- The founder asked for reports saying what was ordered and *why*. The "why"
-- cannot be written after the fact by a model looking at an order — that would
-- be a plausible story about a number, which is exactly the failure this
-- system is built to avoid. So the reasoning is stored at the moment the
-- number is produced, and the report is a retelling of this row.
CREATE TABLE demand_forecasts (
    id          bigserial PRIMARY KEY,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    product_id  bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,

    -- The window this forecast covers, inclusive of both ends.
    horizon_from date NOT NULL,
    horizon_to   date NOT NULL,

    -- Which estimator produced it. Not decoration: intermittent series and
    -- steady ones are forecast by different methods, and knowing which ran is
    -- the first thing anyone debugging a bad order will want.
    --   'croston'  — sparse demand, the common case for a long tail of SKUs
    --   'tsb'      — sparse demand that can also die off entirely
    --   'seasonal' — enough history and enough regularity for a seasonal index
    --   'naive'    — too little history to claim anything better
    method      text NOT NULL,

    -- Expected units over the horizon, and the 90th percentile.
    --
    -- Reordering to the mean leaves the shelf empty half the time by
    -- construction. The quantile is what the order is actually sized on; the
    -- mean is what the report quotes as "ожидаем продать".
    mean_qty    numeric(12,3) NOT NULL,
    p90_qty     numeric(12,3) NOT NULL,

    -- The multiplier applied for the time of year: 1.0 is an average month.
    -- Stored separately from the mean so a report can say "×1.8, потому что
    -- март" rather than presenting a bigger number with no explanation.
    seasonal_factor numeric(8,4) NOT NULL DEFAULT 1,

    -- How much history this rests on, in days with any observation. A forecast
    -- from eleven days of data is not the same claim as one from five hundred,
    -- and the autopilot policy is allowed to treat them differently.
    history_days integer NOT NULL DEFAULT 0,

    -- Everything the estimator used, verbatim, for reconstruction:
    -- the smoothed level, the interval between sales, the seasonal index by
    -- month, the fraction of days censored by a stockout.
    working     jsonb NOT NULL DEFAULT '{}'::jsonb,

    computed_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_forecasts_lookup
    ON demand_forecasts (product_id, horizon_from DESC, computed_at DESC);

CREATE INDEX idx_forecasts_tenant ON demand_forecasts (tenant_id, computed_at DESC);

-- The reorder arithmetic, per product, kept beside the forecast that feeds it.
--
-- Split from demand_forecasts because these change on a different clock: the
-- forecast is recomputed nightly, the policy behind these numbers changes when
-- the founder changes it, and mixing the two makes it impossible to tell which
-- of the two moved when an order looks wrong.
CREATE TABLE replenishment_params (
    product_id   bigint PRIMARY KEY REFERENCES products(id) ON DELETE CASCADE,
    tenant_id    bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,

    -- Units that should be on the shelf when the order is placed, to survive
    -- the supplier's lead time at the forecast rate.
    reorder_point numeric(12,3) NOT NULL DEFAULT 0,

    -- The buffer above that, sized from the *variability* of demand and of the
    -- lead time — not from a flat percentage. A product that sells exactly
    -- three a week needs almost no buffer; one that sells nought or twenty
    -- needs a large one at the same average.
    safety_stock  numeric(12,3) NOT NULL DEFAULT 0,

    -- Order up to this level. The gap between it and the reorder point is what
    -- keeps the agent from sending a tiny order every single day.
    order_up_to   numeric(12,3) NOT NULL DEFAULT 0,

    -- Service level this was sized for, 0..1. The policy's promise: 0.95 means
    -- "empty shelf one restock cycle in twenty, on purpose".
    service_level numeric(4,3) NOT NULL DEFAULT 0.95
        CHECK (service_level > 0 AND service_level < 1),

    computed_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_replenishment_tenant ON replenishment_params (tenant_id);

-- Backtest results: the only honest claim we can make about the forecaster.
--
-- The synthetic generator knows the true seasonal curve it drew from, so a
-- forecast can be scored against truth rather than against itself. This table
-- is what turns "прогноз работает" from an assertion into a number, and it is
-- also the gate on the shadow period: the autopilot is not allowed out of
-- shadow mode on a method that has not been scored.
CREATE TABLE forecast_backtests (
    id          bigserial PRIMARY KEY,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,

    -- The estimator and the slice it was scored on.
    method      text NOT NULL,
    cutoff      date NOT NULL,
    horizon_days integer NOT NULL,

    -- Products scored, and the errors.
    --
    -- MASE rather than MAPE: percentage error is undefined on the zero-sale
    -- days that make up most of an intermittent series, and every attempt to
    -- patch around that quietly re-weights the metric toward the busy SKUs
    -- whose forecasts were never the problem.
    products_scored integer NOT NULL,
    mase        numeric(10,4),
    bias        numeric(10,4),

    -- What the errors would have cost: units short, and units that expired
    -- unsold. Two columns because they are not interchangeable — a shop can
    -- accept one and not the other, and the policy is allowed to say which.
    units_short numeric(14,3),
    units_spoiled numeric(14,3),

    detail      jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_backtests_tenant ON forecast_backtests (tenant_id, created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS forecast_backtests;
DROP TABLE IF EXISTS replenishment_params;
DROP TABLE IF EXISTS demand_forecasts;
-- +goose StatementEnd
