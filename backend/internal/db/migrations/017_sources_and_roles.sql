-- +goose Up
-- +goose StatementBegin

-- Sources used to be a two-value enum hardcoded in Go, in the planner prompt
-- and in every migration. They become rows so that new shops can be connected
-- without a deploy.
CREATE TYPE source_status AS ENUM ('draft', 'live', 'disabled');

CREATE TABLE sources (
    id          smallserial PRIMARY KEY,

    code        text NOT NULL UNIQUE,
    name        text NOT NULL,

    -- Category narrows the candidate list before the planner sees it; the
    -- description is what the planner reads to choose between candidates.
    category    text NOT NULL,
    description text NOT NULL DEFAULT '',

    -- Shown to the buyer alongside results from this source. Replaces the
    -- pharmacy disclaimer that was a Go constant.
    disclaimer  text NOT NULL DEFAULT '',

    -- Prescription-only products are hidden from buyers for this source.
    -- A column, not a guess from the category, so a new pharmacy cannot be
    -- onboarded with the filter silently off.
    exclude_rx  boolean NOT NULL DEFAULT false,

    -- draft: syncing, invisible to buyers. live: visible. disabled: neither.
    status      source_status NOT NULL DEFAULT 'draft',

    owner_id    bigint REFERENCES users(id) ON DELETE SET NULL,

    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_sources_live ON sources (status) WHERE status = 'live';
CREATE INDEX idx_sources_owner ON sources (owner_id);

-- Ids are pinned: products, search_misses, concept_rules and prompt_cache
-- already carry 1 and 2.
INSERT INTO sources (id, code, name, category, description, disclaimer, exclude_rx, status) VALUES
    (1, 'yovar', 'Ёвар', 'grocery',
     'Супермаркет: продукты, напитки, бытовая химия, товары для дома.',
     '',
     false,
     'live'),
    (2, 'dustipharma', 'Дустифарма', 'pharmacy',
     'Аптека: безрецептурные лекарства, витамины, средства гигиены.',
     'Это не медицинская рекомендация. Подбор по симптому не учитывает возраст, беременность, аллергии, хронические болезни и другие принимаемые препараты. Рецептурные препараты не показаны. Проконсультируйтесь с врачом или фармацевтом.',
     true,
     'live');

SELECT setval(pg_get_serial_sequence('sources', 'id'), (SELECT max(id) FROM sources));

ALTER TABLE products
    ADD CONSTRAINT fk_products_source
    FOREIGN KEY (source) REFERENCES sources(id) ON DELETE RESTRICT;

CREATE TYPE user_role AS ENUM ('customer', 'admin', 'superadmin');

ALTER TABLE users
    ADD COLUMN role user_role NOT NULL DEFAULT 'customer';

CREATE INDEX idx_users_role ON users (role) WHERE role <> 'customer';

CREATE TYPE access_level AS ENUM ('read', 'manage');

-- Extra sources a local admin may work with beyond the ones they own.
-- Superadmins bypass this table entirely.
CREATE TABLE admin_source_access (
    user_id    bigint   NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    source_id  smallint NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    level      access_level NOT NULL DEFAULT 'read',

    granted_by bigint REFERENCES users(id) ON DELETE SET NULL,
    granted_at timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (user_id, source_id)
);

CREATE INDEX idx_admin_source_access_source ON admin_source_access (source_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS admin_source_access;
DROP TYPE IF EXISTS access_level;

DROP INDEX IF EXISTS idx_users_role;
ALTER TABLE users DROP COLUMN IF EXISTS role;
DROP TYPE IF EXISTS user_role;

ALTER TABLE products DROP CONSTRAINT IF EXISTS fk_products_source;

DROP TABLE IF EXISTS sources;
DROP TYPE IF EXISTS source_status;

-- +goose StatementEnd
