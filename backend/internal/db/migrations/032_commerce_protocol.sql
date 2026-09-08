-- +goose Up
-- +goose StatementBegin

-- The agentic commerce surface.
--
-- The premise of this class of protocol — Yandex's YCP, OpenAI and Stripe's
-- ACP, Google's AP2 — is that the buyer is no longer a person on a website.
-- It is a language model acting for a person, and it needs a machine-readable
-- way to see what is genuinely in stock, hold it, and pay for it, without
-- rendering a page or clicking anything.
--
-- Three things follow, and all three are why this cannot be a thin wrapper on
-- the existing HTTP handlers:
--
--  1. An agent retries. Networks fail, models restart, orchestrators replay.
--     Every mutating call therefore carries an idempotency key, and the shop
--     is responsible for making a replay harmless rather than expensive.
--
--  2. An agent cannot be trusted with an unbounded wallet. What authorises a
--     purchase is not a session cookie but a mandate: an explicit, bounded
--     grant from a person, with a ceiling and an expiry. This is the same
--     primitive as the autopilot's envelope in 029 — one side of the system
--     spends within limits set by a shopkeeper, the other within limits set by
--     a shopper — and it is deliberately modelled the same way.
--
--  3. An agent will happily accept a plausible answer. So the protocol has to
--     make refusal expressible: "нет в наличии" and "оттенок подобрать не
--     могу" must be structured responses an agent can act on, not prose it has
--     to interpret. A protocol that can only say yes teaches every agent
--     connected to it to hallucinate the no.

-- Who is allowed to talk to the shop on a customer's behalf.
CREATE TABLE commerce_agents (
    id          bigserial PRIMARY KEY,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,

    code        text NOT NULL,
    name        text NOT NULL,

    -- Hashed, never stored raw, and shown to the operator exactly once at
    -- creation. Same argument as any other credential: a table that can be
    -- read is a table that will be.
    api_key_hash text NOT NULL,

    -- What this agent may do: 'catalogue', 'quote', 'checkout', 'orders'.
    -- A recommendation agent that only ever reads should not hold a
    -- credential that can also buy.
    scopes      text[] NOT NULL DEFAULT '{catalogue}',

    -- Ceiling per order for this agent regardless of the mandate it presents.
    -- Belt and braces: a compromised agent with a valid mandate is still
    -- bounded by what the shop was ever willing to sell through it.
    max_order_amount numeric(14,2),

    is_active   boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz,

    UNIQUE (tenant_id, code)
);

CREATE INDEX idx_commerce_agents_key ON commerce_agents (api_key_hash) WHERE is_active;

-- A person's bounded grant to an agent.
--
-- Modelled on AP2's mandate rather than on a session: the question a merchant
-- must be able to answer after the fact is not "was the agent logged in" but
-- "did a human authorise this specific spend". A ceiling and an expiry answer
-- it in a way a session token cannot.
CREATE TABLE commerce_mandates (
    id          bigserial PRIMARY KEY,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    agent_id    bigint NOT NULL REFERENCES commerce_agents(id) ON DELETE CASCADE,

    -- The person, as the shop knows them. Null for a guest mandate issued
    -- against a one-time confirmation.
    user_id     bigint REFERENCES users(id) ON DELETE SET NULL,

    -- Opaque to us: whatever the issuing surface uses to identify the human.
    subject_ref text NOT NULL DEFAULT '',

    -- The grant.
    max_amount  numeric(14,2) NOT NULL CHECK (max_amount > 0),
    used_amount numeric(14,2) NOT NULL DEFAULT 0 CHECK (used_amount >= 0),

    -- Categories the grant does *not* extend to. A person authorising an agent
    -- to reorder their cleanser has not authorised it to buy perfume.
    allow_types text[] NOT NULL DEFAULT '{}',
    deny_types  text[] NOT NULL DEFAULT '{}',

    -- Evidence of consent, as presented by the agent: a signature, a
    -- confirmation id, a screenshot reference. Stored verbatim and never
    -- interpreted here — its meaning belongs to whoever issued it, and our
    -- only job is to be able to produce it when asked.
    consent     jsonb NOT NULL DEFAULT '{}'::jsonb,

    issued_at   timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    revoked_at  timestamptz,

    CONSTRAINT mandate_within_ceiling CHECK (used_amount <= max_amount)
);

CREATE INDEX idx_mandates_agent ON commerce_mandates (agent_id, expires_at DESC);
CREATE INDEX idx_mandates_live  ON commerce_mandates (tenant_id, expires_at)
    WHERE revoked_at IS NULL;

-- A checkout in progress.
--
-- The five-call shape of ACP — create, update, get, complete, cancel — is
-- adopted deliberately rather than invented. Any agent already speaking that
-- shape can be pointed here with a base URL and a key, and the shape is a
-- reasonable one: a session that accumulates state beats a single fat call
-- that has to be got right first time by something that cannot see the shop.
CREATE TYPE commerce_session_status AS ENUM (
    'open',        -- being assembled
    'ready',       -- priced, reserved, payable
    'completed',   -- paid, order placed
    'cancelled',
    'expired'      -- the reservation lapsed
);

CREATE TABLE commerce_sessions (
    id          bigserial PRIMARY KEY,

    -- The identifier the agent holds. A random token rather than the row id:
    -- a sequential id in an agent's hands is an invitation to walk it.
    token       text NOT NULL UNIQUE,

    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    agent_id    bigint NOT NULL REFERENCES commerce_agents(id) ON DELETE RESTRICT,
    mandate_id  bigint REFERENCES commerce_mandates(id) ON DELETE SET NULL,
    source      smallint NOT NULL,

    status      commerce_session_status NOT NULL DEFAULT 'open',

    currency    char(3) NOT NULL DEFAULT 'TJS',
    subtotal    numeric(14,2) NOT NULL DEFAULT 0,
    total       numeric(14,2) NOT NULL DEFAULT 0,

    -- The quote's expiry.
    --
    -- An agent that was quoted a price twenty minutes ago has told a person
    -- that price. Honouring it after the shelf has moved is a loss; changing
    -- it silently is a lie. So a quote expires, and the protocol makes the
    -- agent re-ask rather than either.
    quote_expires_at timestamptz,

    -- Structured refusals, carried on the session so an agent can relay them
    -- to a person verbatim:
    --   [{"code":"shade_unknown","product_id":123,"message":"..."}]
    --
    -- A field rather than an error, because a basket can be mostly fine: four
    -- lines fulfilled and one shade the shop will not guess at is a normal
    -- outcome, not a failure.
    notices     jsonb NOT NULL DEFAULT '[]'::jsonb,

    idempotency_key text,

    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz,

    UNIQUE (agent_id, idempotency_key)
);

CREATE INDEX idx_commerce_sessions_tenant ON commerce_sessions (tenant_id, created_at DESC);
CREATE INDEX idx_commerce_sessions_expiry ON commerce_sessions (quote_expires_at)
    WHERE status IN ('open', 'ready');

CREATE TABLE commerce_session_items (
    id          bigserial PRIMARY KEY,
    session_id  bigint NOT NULL REFERENCES commerce_sessions(id) ON DELETE CASCADE,
    product_id  bigint NOT NULL REFERENCES products(id) ON DELETE RESTRICT,

    qty         integer NOT NULL CHECK (qty > 0),
    unit_price  numeric(12,2) NOT NULL,

    -- Set when this line is a substitute for something the agent asked for and
    -- the shop did not have. Carrying it explicitly is what stops an agent
    -- presenting a substitution as the thing that was requested.
    requested_product_id bigint REFERENCES products(id) ON DELETE SET NULL,
    substitution_reason  text,

    created_at  timestamptz NOT NULL DEFAULT now(),

    UNIQUE (session_id, product_id)
);

CREATE INDEX idx_commerce_items_session ON commerce_session_items (session_id);

-- Stock held for a session that has not yet paid.
--
-- Without this the protocol is a lie by omission: an agent is told five units
-- are available, spends ninety seconds confirming with a person, and finds
-- four. Reservations are what make "в наличии" mean something to a caller who
-- is not standing in the shop.
--
-- They expire. A reservation that never lapses is an outage waiting for a
-- crashed agent: the shelf empties on paper while the stock sits there.
CREATE TABLE commerce_reservations (
    id          bigserial PRIMARY KEY,
    session_id  bigint NOT NULL REFERENCES commerce_sessions(id) ON DELETE CASCADE,
    batch_id    bigint NOT NULL REFERENCES inventory_batches(id) ON DELETE CASCADE,

    qty         integer NOT NULL CHECK (qty > 0),

    expires_at  timestamptz NOT NULL,
    released_at timestamptz,

    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_reservations_due ON commerce_reservations (expires_at)
    WHERE released_at IS NULL;

CREATE INDEX idx_reservations_batch ON commerce_reservations (batch_id)
    WHERE released_at IS NULL;

-- Available stock, net of live reservations.
--
-- A view rather than a column so it cannot drift. Every read path that means
-- "can this be sold right now" goes through here; `products.stock` continues
-- to mean "physically present", which is a different and also useful number.
CREATE VIEW product_availability AS
SELECT p.id AS product_id,
       p.source,
       COALESCE(SUM(b.qty_on_hand), 0)                       AS on_hand,
       COALESCE(SUM(b.qty_on_hand), 0) - COALESCE(r.held, 0) AS available,
       MIN(b.expiry_date) FILTER (WHERE b.qty_on_hand > 0)   AS nearest_expiry
  FROM products p
  LEFT JOIN inventory_batches b ON b.product_id = p.id AND b.qty_on_hand > 0
  LEFT JOIN LATERAL (
      SELECT SUM(res.qty) AS held
        FROM commerce_reservations res
        JOIN inventory_batches rb ON rb.id = res.batch_id
       WHERE rb.product_id = p.id
         AND res.released_at IS NULL
         AND res.expires_at > now()
  ) r ON true
 WHERE p.deleted_at IS NULL
 GROUP BY p.id, p.source, r.held;

COMMENT ON VIEW product_availability IS
    'Sellable stock: on hand minus live reservations. The number an agent is told.';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP VIEW IF EXISTS product_availability;
DROP TABLE IF EXISTS commerce_reservations;
DROP TABLE IF EXISTS commerce_session_items;
DROP TABLE IF EXISTS commerce_sessions;
DROP TYPE IF EXISTS commerce_session_status;
DROP TABLE IF EXISTS commerce_mandates;
DROP TABLE IF EXISTS commerce_agents;
-- +goose StatementEnd
