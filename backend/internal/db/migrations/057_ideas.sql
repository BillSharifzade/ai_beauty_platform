-- +goose Up

-- Photos in the diary: check-in and «до/после». Private to the person: the
-- file is served only to its owner, never at /files/{id}.
ALTER TABLE files ADD COLUMN IF NOT EXISTS private boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS skin_photos (
    id         bigserial PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    taken_on   date NOT NULL,
    label      text NOT NULL DEFAULT 'checkin' CHECK (label IN ('checkin', 'before', 'after')),
    file_id    uuid NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    note       text,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS skin_photos_user_day ON skin_photos (user_id, taken_on DESC);

-- The cycle, opt-in only: off until the person turns it on, gone when they
-- turn it off.
ALTER TABLE skin_profiles
    ADD COLUMN IF NOT EXISTS cycle_opt_in  boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS cycle_length  smallint,
    ADD COLUMN IF NOT EXISTS cycle_last_on date;

-- The language the assistant answers in.
ALTER TABLE user_settings ADD COLUMN IF NOT EXISTS lang text NOT NULL DEFAULT 'ru' CHECK (lang IN ('ru', 'tg'));

-- People the buyer buys for: named cards the chat and the lists read.
CREATE TABLE IF NOT EXISTS family_members (
    id         bigserial PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       text NOT NULL,
    relation   text NOT NULL DEFAULT '',
    age_group  text NOT NULL DEFAULT '',
    skin_type  text NOT NULL DEFAULT '',
    concerns   text[] NOT NULL DEFAULT '{}',
    avoid_inci text[] NOT NULL DEFAULT '{}',
    note       text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS family_members_user ON family_members (user_id);

-- 👍/👎 on an answer, with a word if the person has one.
ALTER TABLE chat_messages
    ADD COLUMN IF NOT EXISTS vote      smallint CHECK (vote IN (-1, 1)),
    ADD COLUMN IF NOT EXISTS vote_note text,
    ADD COLUMN IF NOT EXISTS voted_at  timestamptz;

-- «Сообщить, когда подешевеет».
CREATE TABLE IF NOT EXISTS product_alerts (
    id         bigserial PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    product_id bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    price_at   numeric(12,2) NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    fired_at   timestamptz,
    UNIQUE (user_id, product_id)
);

-- Every price the shop ever showed, for brand pages and elasticity.
CREATE TABLE IF NOT EXISTS price_history (
    product_id bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    price      numeric(12,2) NOT NULL,
    seen_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (product_id, seen_at)
);
INSERT INTO price_history (product_id, price, seen_at)
SELECT id, price, now() FROM products WHERE price IS NOT NULL AND deleted_at IS NULL
ON CONFLICT DO NOTHING;

-- Promotions tied to what sits on the shelf, and the segment they go to.
CREATE TABLE IF NOT EXISTS promotions (
    id         bigserial PRIMARY KEY,
    tenant_id  bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    title      text NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('two_for_one', 'percent')),
    brand      text NOT NULL DEFAULT '',
    step       text NOT NULL DEFAULT '',
    percent    smallint NOT NULL DEFAULT 0,
    starts_on  date NOT NULL DEFAULT CURRENT_DATE,
    ends_on    date NOT NULL DEFAULT CURRENT_DATE + 14,
    segment    jsonb NOT NULL DEFAULT '{}'::jsonb,
    status     text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'ended')),
    created_by bigint,
    created_at timestamptz NOT NULL DEFAULT now(),
    sent_at    timestamptz,
    sent_count int NOT NULL DEFAULT 0
);

-- Challenges: a streak or a number of entries for points on the Refresh ledger.
CREATE TABLE IF NOT EXISTS challenges (
    id         bigserial PRIMARY KEY,
    tenant_id  bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    title      text NOT NULL,
    text       text NOT NULL DEFAULT '',
    rule       text NOT NULL CHECK (rule IN ('streak', 'entries', 'checks')),
    target     int NOT NULL,
    points     int NOT NULL,
    starts_on  date NOT NULL DEFAULT CURRENT_DATE,
    ends_on    date NOT NULL DEFAULT CURRENT_DATE + 30,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS challenge_progress (
    challenge_id   bigint NOT NULL REFERENCES challenges(id) ON DELETE CASCADE,
    user_id        bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    joined_at      timestamptz NOT NULL DEFAULT now(),
    progress       int NOT NULL DEFAULT 0,
    completed_at   timestamptz,
    points_awarded boolean NOT NULL DEFAULT false,
    PRIMARY KEY (challenge_id, user_id)
);
INSERT INTO challenges (tenant_id, title, text, rule, target, points, starts_on, ends_on)
SELECT t.id, c.title, c.text, c.rule, c.target, c.points, CURRENT_DATE, CURRENT_DATE + 30
  FROM tenants t,
       (VALUES
         ('Семь дней подряд', 'Весь уход утром и вечером семь дней без пропуска.', 'streak', 7, 70),
         ('Дневник две недели', 'Четырнадцать записей о коже за месяц — и будет с чем сравнить.', 'entries', 14, 50),
         ('Тридцать отметок', 'Тридцать отмеченных шагов за месяц.', 'checks', 30, 40)
       ) AS c(title, text, rule, target, points)
 WHERE NOT EXISTS (SELECT 1 FROM challenges WHERE tenant_id = t.id);

-- A gift wrapped and signed, and a pickup slot.
ALTER TABLE carts
    ADD COLUMN IF NOT EXISTS gift_wrap     boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS gift_card     text,
    ADD COLUMN IF NOT EXISTS pickup_source text,
    ADD COLUMN IF NOT EXISTS pickup_slot   timestamptz;

-- +goose Down
ALTER TABLE carts DROP COLUMN IF EXISTS gift_wrap, DROP COLUMN IF EXISTS gift_card, DROP COLUMN IF EXISTS pickup_source, DROP COLUMN IF EXISTS pickup_slot;
DROP TABLE IF EXISTS challenge_progress;
DROP TABLE IF EXISTS challenges;
DROP TABLE IF EXISTS promotions;
DROP TABLE IF EXISTS price_history;
DROP TABLE IF EXISTS product_alerts;
ALTER TABLE chat_messages DROP COLUMN IF EXISTS vote, DROP COLUMN IF EXISTS vote_note, DROP COLUMN IF EXISTS voted_at;
DROP TABLE IF EXISTS family_members;
ALTER TABLE user_settings DROP COLUMN IF EXISTS lang;
ALTER TABLE skin_profiles DROP COLUMN IF EXISTS cycle_opt_in, DROP COLUMN IF EXISTS cycle_length, DROP COLUMN IF EXISTS cycle_last_on;
DROP TABLE IF EXISTS skin_photos;
ALTER TABLE files DROP COLUMN IF EXISTS private;
