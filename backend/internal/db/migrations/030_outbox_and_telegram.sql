-- +goose Up
-- +goose StatementBegin

-- Everything the system says to the outside world passes through here.
--
-- A purchase order that is "sent" by calling an SMTP server inside the same
-- transaction that marked it sent has two failure modes and both are bad: the
-- mail goes out and the transaction rolls back, so the shop is billed for
-- stock the system does not know it ordered; or the transaction commits and
-- the mail fails, so the shelf stays empty and the record says otherwise.
--
-- The outbox removes the choice. The decision and the intent to send commit
-- together; delivery is a separate, retryable act by a separate loop. This is
-- the same reason `sync_runs` exists in the inherited schema, applied to the
-- side of the system that talks rather than listens.
CREATE TYPE outbox_status AS ENUM ('pending', 'sending', 'sent', 'failed', 'dead');

CREATE TABLE outbox (
    id          bigserial PRIMARY KEY,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,

    -- 'email', 'telegram'. The dispatcher picks an adapter by this value, so a
    -- new channel is a new adapter and not a migration.
    channel     text NOT NULL,
    recipient   text NOT NULL,

    -- 'purchase_order', 'daily_digest', 'alert', 'idea'.
    kind        text NOT NULL,

    subject     text NOT NULL DEFAULT '',
    body        text NOT NULL DEFAULT '',
    payload     jsonb NOT NULL DEFAULT '{}'::jsonb,

    -- The same shortage is still a shortage on the next tick of a worker that
    -- runs every minute. Without this, a dispatch that is slow rather than
    -- failed is retried into a duplicate order at a real supplier.
    idempotency_key text NOT NULL,

    status      outbox_status NOT NULL DEFAULT 'pending',
    attempts    integer NOT NULL DEFAULT 0,
    last_error  text,

    -- Exponential backoff lives here rather than in the dispatcher's memory,
    -- so a restart does not reset every failing message to "try immediately"
    -- and hammer a supplier's mail server.
    next_attempt_at timestamptz NOT NULL DEFAULT now(),

    created_at  timestamptz NOT NULL DEFAULT now(),
    sent_at     timestamptz,

    UNIQUE (tenant_id, idempotency_key)
);

-- The dispatcher's only query: what is due, oldest first.
CREATE INDEX idx_outbox_due
    ON outbox (next_attempt_at)
    WHERE status IN ('pending', 'failed');

CREATE INDEX idx_outbox_tenant ON outbox (tenant_id, created_at DESC);

-- Who the bot is allowed to talk to.
--
-- The Telegram bot is a second console onto the money, and its authentication
-- is weaker than the web admin's: the phone is unlocked on a table, and
-- accounts get stolen. So the link is explicit — a row here, created from the
-- web admin by someone already authenticated — and never inferred from
-- whoever happens to message the bot.
CREATE TABLE telegram_links (
    id          bigserial PRIMARY KEY,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id     bigint REFERENCES users(id) ON DELETE SET NULL,

    telegram_user_id bigint NOT NULL,
    telegram_chat_id bigint NOT NULL,
    display_name     text NOT NULL DEFAULT '',

    -- 'owner' may widen the envelope (with confirmation); 'viewer' may read
    -- and may stop. Note that stopping is available to both: the brake is
    -- lighter than the accelerator on purpose.
    role        text NOT NULL DEFAULT 'viewer',

    -- Set while a widening command waits for its second confirmation. Cleared
    -- on confirm, on cancel, and on timeout — a pending change that is never
    -- answered must expire rather than wait forever for a wrong thumb.
    pending_action jsonb,
    pending_expires_at timestamptz,

    is_active   boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz,

    UNIQUE (tenant_id, telegram_user_id)
);

CREATE INDEX idx_telegram_links_user ON telegram_links (telegram_user_id) WHERE is_active;

-- The morning digest, kept after it is sent.
--
-- Two reasons it is a table and not just an outbox row. The founder asks the
-- bot follow-up questions about a report sent hours ago, and the bot needs the
-- report to answer from rather than regenerating a slightly different one. And
-- the digest is the daily record of what the autopilot did — deleting it once
-- delivered would throw away the history the founder asked for.
CREATE TABLE digests (
    id          bigserial PRIMARY KEY,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,

    period_date date NOT NULL,

    -- Structured first, prose second. The numbers are computed; the text is a
    -- retelling of this object by the model, and can be regenerated from it in
    -- another language or another length without recomputing anything.
    facts       jsonb NOT NULL DEFAULT '{}'::jsonb,
    narrative   text NOT NULL DEFAULT '',

    -- Proposals the agent wants a human to consider: a markdown on stock that
    -- will expire, a supplier whose reliability is drifting, a product whose
    -- demand is outgrowing its shelf. Separated from facts because these are
    -- suggestions rather than observations, and must be readable as such.
    ideas       jsonb NOT NULL DEFAULT '[]'::jsonb,

    created_at  timestamptz NOT NULL DEFAULT now(),

    UNIQUE (tenant_id, period_date)
);

CREATE INDEX idx_digests_tenant ON digests (tenant_id, period_date DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS digests;
DROP TABLE IF EXISTS telegram_links;
DROP TABLE IF EXISTS outbox;
DROP TYPE IF EXISTS outbox_status;
-- +goose StatementEnd
