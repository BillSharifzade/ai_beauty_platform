-- +goose Up
-- +goose StatementBegin

-- The skin diary.
--
-- The brief that started this said it in four words: "Без диагнозов." That is
-- not a disclaimer to paste at the bottom of a screen, it is a constraint on
-- what may be stored. A system that records "acne vulgaris, moderate" has made
-- a diagnosis whatever its interface says; one that records "высыпания на
-- подбородке, стало меньше" has recorded an observation the person made about
-- themselves.
--
-- So every column here is either something the person reported, or something
-- arithmetic derived from what they reported. Nothing infers a condition, and
-- nothing here is a medical record.
CREATE TABLE skin_profiles (
    user_id     bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,

    -- References the closed vocabularies from 025 rather than free text, so
    -- what the diary records and what the catalogue is tagged with are the
    -- same words. Otherwise a recommendation cannot join to anything.
    skin_type   text REFERENCES skin_types(code) ON DELETE SET NULL,
    concerns    text[] NOT NULL DEFAULT '{}',

    -- Ingredients this person has told us to keep away from, by INCI. Their
    -- statement, not our conclusion — but binding: a routine that includes one
    -- of these is a bug, not a suggestion.
    avoid_inci  text[] NOT NULL DEFAULT '{}',

    -- Budget per routine, in the tenant's currency. The assistant's
    -- recommendations are constrained by it; a perfect routine nobody can
    -- afford is not a recommendation.
    budget      numeric(12,2),

    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_skin_profiles_tenant ON skin_profiles (tenant_id);

-- One entry per person per day.
--
-- Deliberately coarse. Asking someone to rate six axes daily produces three
-- days of diligent data and then silence; asking for a few taps produces a
-- series long enough to show a trend. The series is the product here — a
-- single entry says nothing, and the assistant must not pretend otherwise.
CREATE TABLE skin_diary_entries (
    id          bigserial PRIMARY KEY,
    user_id     bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    entry_date  date NOT NULL,

    -- Self-reported, 1..5, all optional. A person who only ever answers the
    -- first two questions still produces a usable series for those two.
    hydration   smallint CHECK (hydration   BETWEEN 1 AND 5),
    oiliness    smallint CHECK (oiliness    BETWEEN 1 AND 5),
    irritation  smallint CHECK (irritation  BETWEEN 1 AND 5),
    breakouts   smallint CHECK (breakouts   BETWEEN 1 AND 5),
    overall     smallint CHECK (overall     BETWEEN 1 AND 5),

    -- Context that moves skin and has nothing to do with cosmetics: sleep,
    -- cycle phase, weather, stress. Recorded because without it the diary
    -- credits a serum for a good week that a holiday caused — and the whole
    -- point of tracking is to stop guessing about that.
    context     jsonb NOT NULL DEFAULT '{}'::jsonb,

    note        text NOT NULL DEFAULT '',

    created_at  timestamptz NOT NULL DEFAULT now(),

    UNIQUE (user_id, entry_date)
);

CREATE INDEX idx_diary_user_date ON skin_diary_entries (user_id, entry_date DESC);

-- What the person is actually using, and since when.
--
-- Without this the diary is a mood chart. The only interesting question it can
-- answer — "стало лучше после того, как я начала это" — needs the date the
-- routine changed, so changes are rows with their own start and end rather
-- than edits to one current routine.
CREATE TABLE routines (
    id          bigserial PRIMARY KEY,
    user_id     bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,

    -- 'morning' | 'evening'.
    time_of_day text NOT NULL,

    -- Written by the assistant, kept as text so the advice given can be read
    -- back exactly as it was given, even after the products change.
    rationale   text NOT NULL DEFAULT '',

    started_on  date NOT NULL DEFAULT CURRENT_DATE,
    ended_on    date,

    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_routines_user ON routines (user_id, started_on DESC);

CREATE TABLE routine_steps (
    id          bigserial PRIMARY KEY,
    routine_id  bigint NOT NULL REFERENCES routines(id) ON DELETE CASCADE,
    product_id  bigint REFERENCES products(id) ON DELETE SET NULL,

    -- Order in the routine: cleanse, tone, treat, moisturise, protect. Stored
    -- because applying a serum after a cream wastes the serum, and the order
    -- is advice in its own right.
    step_no     smallint NOT NULL,
    step_kind   text NOT NULL,

    -- Days of the week this step applies to, 1=Mon. Retinol is not a daily
    -- step for most people, and a routine that cannot express that will be
    -- followed wrongly or not at all.
    days_of_week smallint[] NOT NULL DEFAULT '{1,2,3,4,5,6,7}',

    note        text NOT NULL DEFAULT '',

    UNIQUE (routine_id, step_no)
);

CREATE INDEX idx_routine_steps_product ON routine_steps (product_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS routine_steps;
DROP TABLE IF EXISTS routines;
DROP TABLE IF EXISTS skin_diary_entries;
DROP TABLE IF EXISTS skin_profiles;
-- +goose StatementEnd
