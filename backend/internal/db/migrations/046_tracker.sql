-- +goose Up
-- +goose StatementBegin

-- The beauty tracker: what was actually done today, and how to be reminded.
--
-- routine_checks is the tick beside each step. One row per person, day, half
-- of the day and step; re-ticking replaces the row. The routine the step
-- belonged to is kept so a day's completeness can be judged against the plan
-- that was current then, not the one that replaced it.
CREATE TABLE routine_checks (
    user_id     bigint      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    day         date        NOT NULL,
    time_of_day text        NOT NULL CHECK (time_of_day IN ('morning', 'evening', 'makeup')),
    step_no     smallint    NOT NULL,
    routine_id  bigint      REFERENCES routines(id) ON DELETE SET NULL,
    done        boolean     NOT NULL DEFAULT false,
    note        text,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, day, time_of_day, step_no)
);

-- Where the browser asked to be reached. The endpoint is the identity: the
-- same browser re-subscribing lands on the same row.
CREATE TABLE push_subscriptions (
    id         bigserial   PRIMARY KEY,
    user_id    bigint      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    endpoint   text        NOT NULL UNIQUE,
    p256dh     text        NOT NULL,
    auth       text        NOT NULL,
    user_agent text,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX push_subscriptions_user_idx ON push_subscriptions (user_id);

-- When a person wants to be reminded, in their own clock.
CREATE TABLE reminder_settings (
    user_id       bigint      PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    enabled       boolean     NOT NULL DEFAULT true,
    tz            text        NOT NULL DEFAULT 'Asia/Dushanbe',
    morning_at    time        NOT NULL DEFAULT '08:00',
    evening_at    time        NOT NULL DEFAULT '21:00',
    spf_enabled   boolean     NOT NULL DEFAULT true,
    spf_every_min integer     NOT NULL DEFAULT 120,
    spf_from      time        NOT NULL DEFAULT '10:00',
    spf_to        time        NOT NULL DEFAULT '18:00',
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- One row per reminder slot actually sent. The unique key is what makes a
-- slot go out once, whatever the worker loop remembers.
CREATE TABLE push_deliveries (
    id      bigserial   PRIMARY KEY,
    user_id bigint      NOT NULL,
    kind    text        NOT NULL,
    slot_at timestamptz NOT NULL,
    sent_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, kind, slot_at)
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS push_deliveries;
DROP TABLE IF EXISTS reminder_settings;
DROP TABLE IF EXISTS push_subscriptions;
DROP TABLE IF EXISTS routine_checks;
-- +goose StatementEnd
