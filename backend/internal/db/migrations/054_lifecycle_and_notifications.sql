-- +goose Up
-- +goose StatementBegin

-- How long a product lasts, and how long it keeps.
--
-- Two numbers on a product, both editable by the shop: usage_days is how
-- long one pack lasts a person using it normally («карандаш для губ — три
-- недели»), shelf_life_days is how long it keeps from the day it is bought.
-- The card's step gives a default when the product has none, and the
-- person's own purchase history overrides both when it is long enough.
ALTER TABLE products ADD COLUMN IF NOT EXISTS usage_days      integer;
ALTER TABLE products ADD COLUMN IF NOT EXISTS shelf_life_days integer;

CREATE TABLE IF NOT EXISTS lifecycle_defaults (
    step            text PRIMARY KEY,
    usage_days      integer NOT NULL CHECK (usage_days > 0),
    shelf_life_days integer NOT NULL CHECK (shelf_life_days > 0),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

INSERT INTO lifecycle_defaults (step, usage_days, shelf_life_days) VALUES
    ('default',        90, 1095),
    ('cleanse',        60, 1095), ('tone', 60, 1095), ('exfoliate', 90, 1095),
    ('treat',          60,  730), ('moisturise', 75, 1095), ('eyes', 90, 730),
    ('lips',           30,  730), ('mask', 30, 1095), ('protect', 45, 730),
    ('hair_wash',      45, 1095), ('hair_condition', 60, 1095), ('hair_mask', 60, 1095),
    ('hair_treat',     90, 1095), ('hair_style', 90, 1095),
    ('body_wash',      45, 1095), ('body_care', 60, 1095), ('hands', 45, 1095), ('feet', 60, 1095),
    ('makeup_base',   120,  730), ('makeup_face', 120, 730), ('makeup_cheeks', 240, 730),
    ('makeup_brows',  120,  730), ('makeup_eyes', 90, 365), ('makeup_lips', 60, 730),
    ('makeup_fix',    120,  730)
ON CONFLICT (step) DO NOTHING;

-- One row per purchase a person made of a product: when it will run out and
-- when it will go off, what the estimate rests on, and what the person said
-- when asked.
CREATE TABLE IF NOT EXISTS product_lifecycles (
    id              bigserial PRIMARY KEY,
    user_id         bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    product_id      bigint NOT NULL,
    ext_id          text NOT NULL,
    bought_at       timestamptz NOT NULL,
    qty             integer NOT NULL DEFAULT 1,

    usage_days      integer NOT NULL,
    shelf_life_days integer NOT NULL,
    -- personal: the person's own purchase interval; product: the shop's
    -- number on the product; step: the default for the card's step;
    -- default: the catalogue-wide default.
    basis           text NOT NULL,

    ends_on         date NOT NULL,
    expires_on      date NOT NULL,

    -- active: nothing to say yet; ending: runs out within the window;
    -- expired: past shelf life; ended: the person said so; still: the
    -- person said it is still there; dismissed: never again for this one;
    -- replaced: a later purchase of the same product supersedes this row.
    status          text NOT NULL DEFAULT 'active',
    answer          text,
    answered_at     timestamptz,
    cart_id         bigint,
    notified_at     timestamptz,

    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, product_id, bought_at)
);
CREATE INDEX IF NOT EXISTS idx_product_lifecycles_due ON product_lifecycles (user_id, status, ends_on);

-- What a person's answers taught us about how fast they use a product.
CREATE TABLE IF NOT EXISTS usage_rates (
    user_id     bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    ext_id      text NOT NULL,
    usage_days  integer NOT NULL,
    samples     integer NOT NULL DEFAULT 1,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, ext_id)
);

-- The notifications centre: one row per thing the app has to tell a person,
-- read by the banners, the profile and the push loop alike.
CREATE TABLE IF NOT EXISTS notifications (
    id           bigserial PRIMARY KEY,
    user_id      bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind         text NOT NULL,
    title        text NOT NULL,
    body         text NOT NULL DEFAULT '',
    payload      jsonb NOT NULL DEFAULT '{}',
    created_at   timestamptz NOT NULL DEFAULT now(),
    read_at      timestamptz,
    acted_at     timestamptz,
    dismissed_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_notifications_user ON notifications (user_id, created_at DESC)
    WHERE dismissed_at IS NULL;

-- What people do in the app, for the profile and for the chips.
CREATE TABLE IF NOT EXISTS events (
    id       bigserial PRIMARY KEY,
    user_id  bigint REFERENCES users(id) ON DELETE CASCADE,
    kind     text NOT NULL,
    payload  jsonb NOT NULL DEFAULT '{}',
    at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_events_user ON events (user_id, at DESC);

-- Files people upload: guides, photos. Stored on a volume, named by id.
CREATE TABLE IF NOT EXISTS files (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id   bigint REFERENCES users(id) ON DELETE SET NULL,
    kind       text NOT NULL,
    name       text NOT NULL,
    mime       text NOT NULL,
    size       bigint NOT NULL,
    path       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Feature flags and knobs of a tenant, as one document.
ALTER TABLE tenants ADD COLUMN IF NOT EXISTS settings jsonb NOT NULL DEFAULT '{}';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE tenants DROP COLUMN IF EXISTS settings;
DROP TABLE IF EXISTS files;
DROP TABLE IF EXISTS events;
DROP TABLE IF EXISTS notifications;
DROP TABLE IF EXISTS usage_rates;
DROP TABLE IF EXISTS product_lifecycles;
DROP TABLE IF EXISTS lifecycle_defaults;
ALTER TABLE products DROP COLUMN IF EXISTS shelf_life_days;
ALTER TABLE products DROP COLUMN IF EXISTS usage_days;
-- +goose StatementEnd
