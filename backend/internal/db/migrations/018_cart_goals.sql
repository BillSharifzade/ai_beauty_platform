-- +goose Up
-- +goose StatementBegin

-- Whether a position is required for the task or merely nice to have. The
-- planner fills this in; it is what "не хватает для полноценного плова" reads.
CREATE TYPE item_role AS ENUM ('core', 'optional');

-- One row per task the buyer asked for ("Плов на 6"). A cart accumulates
-- several: the buyer asks for pilaf, then for fever medicine, and the two must
-- not be judged for completeness together.
--
-- The shop lives on the item, not here, because a single task can be filled
-- from several shops: if the pilaf needs cumin and the supermarket has none,
-- the cumin comes from elsewhere and still counts towards the same pilaf.
CREATE TABLE cart_goals (
    id         bigserial PRIMARY KEY,
    cart_id    bigint NOT NULL REFERENCES carts(id) ON DELETE CASCADE,
    goal       text   NOT NULL,
    position   int    NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_cart_goals_cart ON cart_goals (cart_id, position, id);

ALTER TABLE cart_items
    ADD COLUMN goal_id   bigint   REFERENCES cart_goals(id) ON DELETE CASCADE,
    ADD COLUMN source_id smallint REFERENCES sources(id) ON DELETE RESTRICT,
    ADD COLUMN role      item_role NOT NULL DEFAULT 'core',
    -- Switched off by the buyer: still listed, not bought, and counted as
    -- missing. Distinct from deletion, which forgets the position entirely.
    ADD COLUMN excluded  boolean NOT NULL DEFAULT false;

CREATE INDEX idx_cart_items_goal ON cart_items (goal_id, position, id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS idx_cart_items_goal;

ALTER TABLE cart_items
    DROP COLUMN IF EXISTS excluded,
    DROP COLUMN IF EXISTS role,
    DROP COLUMN IF EXISTS source_id,
    DROP COLUMN IF EXISTS goal_id;

DROP TABLE IF EXISTS cart_goals;
DROP TYPE IF EXISTS item_role;

-- +goose StatementEnd
