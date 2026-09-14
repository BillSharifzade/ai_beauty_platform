-- +goose Up
-- +goose StatementBegin

-- What the assistant remembers about a person, one line at a time.
--
-- Written by the light model after a chat («не любит запах роз», «берёт
-- мужу — сухая кожа»), by the admin, or by the system (an answer to a
-- lifecycle question). Every line is visible to the person and deletable;
-- a deleted line is gone from every prompt from the next turn.
CREATE TABLE IF NOT EXISTS client_notes (
    id         bigserial PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    note       text NOT NULL,
    source     text NOT NULL DEFAULT 'chat',
    session_id bigint,
    created_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_client_notes_user ON client_notes (user_id, created_at DESC) WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS user_settings (
    user_id        bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    memory_enabled boolean NOT NULL DEFAULT true,
    updated_at     timestamptz NOT NULL DEFAULT now()
);

-- Slow movers: the second reason a product is marked down. Off, shadow or
-- active like the expiry autopilot, with its own window.
ALTER TABLE autopilot_policies ADD COLUMN IF NOT EXISTS slow_mode text NOT NULL DEFAULT 'shadow';
ALTER TABLE autopilot_policies ADD COLUMN IF NOT EXISTS slow_days integer NOT NULL DEFAULT 45;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE autopilot_policies DROP COLUMN IF EXISTS slow_days;
ALTER TABLE autopilot_policies DROP COLUMN IF EXISTS slow_mode;
DROP TABLE IF EXISTS user_settings;
DROP TABLE IF EXISTS client_notes;
-- +goose StatementEnd
