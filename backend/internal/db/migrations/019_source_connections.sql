-- +goose Up
-- +goose StatementBegin

-- How a shop hands us its catalogue.
CREATE TYPE connection_kind AS ENUM ('postgres', 'api', 'csv');

CREATE TABLE source_connections (
    source_id smallint PRIMARY KEY REFERENCES sources(id) ON DELETE CASCADE,

    kind connection_kind NOT NULL,

    -- Encrypted with AES-GCM: the shop's DSN, or the bearer token for its API.
    -- Never returned to the client — the admin panel can only replace it.
    secret bytea,

    -- Everything that is not a secret: which table to read, how its columns map
    -- onto ours, which URL to call. Kept as jsonb because each kind needs a
    -- different shape and none of it is queried.
    settings jsonb NOT NULL DEFAULT '{}',

    sync_interval_seconds int NOT NULL DEFAULT 300
        CHECK (sync_interval_seconds >= 60),

    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- One row per source: where the last sync got to.
CREATE TABLE source_sync_state (
    source_id smallint PRIMARY KEY REFERENCES sources(id) ON DELETE CASCADE,

    -- Hash of the whole payload. Cheap gate: equal means nothing changed and
    -- the diff is skipped entirely.
    payload_hash text NOT NULL DEFAULT '',

    last_run_at timestamptz,
    last_ok_at  timestamptz,
    last_error  text NOT NULL DEFAULT '',

    rows_seen     bigint NOT NULL DEFAULT 0,
    rows_inserted bigint NOT NULL DEFAULT 0,
    rows_updated  bigint NOT NULL DEFAULT 0,
    rows_deleted  bigint NOT NULL DEFAULT 0
);

CREATE TYPE sync_status AS ENUM ('ok', 'unchanged', 'failed', 'blocked');

-- History, so an admin can answer "why did the catalogue shrink last night".
CREATE TABLE sync_runs (
    id        bigserial PRIMARY KEY,
    source_id smallint NOT NULL REFERENCES sources(id) ON DELETE CASCADE,

    status      sync_status NOT NULL,
    started_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,

    rows_seen     bigint NOT NULL DEFAULT 0,
    rows_inserted bigint NOT NULL DEFAULT 0,
    rows_updated  bigint NOT NULL DEFAULT 0,
    rows_deleted  bigint NOT NULL DEFAULT 0,

    error text NOT NULL DEFAULT ''
);

CREATE INDEX idx_sync_runs_source ON sync_runs (source_id, started_at DESC);

-- Per-row fingerprint. The gate hash says "something changed"; this says which
-- rows, so a price change on one product does not rewrite fifty thousand.
ALTER TABLE products
    ADD COLUMN row_hash text NOT NULL DEFAULT '';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE products DROP COLUMN IF EXISTS row_hash;

DROP TABLE IF EXISTS sync_runs;
DROP TYPE IF EXISTS sync_status;

DROP TABLE IF EXISTS source_sync_state;
DROP TABLE IF EXISTS source_connections;
DROP TYPE IF EXISTS connection_kind;

-- +goose StatementEnd
