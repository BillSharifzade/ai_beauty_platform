-- +goose Up
-- +goose StatementBegin

-- The axes a cosmetic product is chosen along.
--
-- The catalogue inherited from the grocery assistant knows a product's type,
-- its qualifiers and its brand. That is enough to tell detergent from mustard
-- powder. It is not enough to tell one niacinamide serum from another, and the
-- difference between those two is the whole product.
--
-- A buyer asking for "сыворотка с ниацинамидом 10%" is not naming a product.
-- They are naming an active substance and a concentration, and every bottle
-- carrying that pair is an honest answer. This is why substitution works for
-- skincare at all: the thing being matched is chemistry, not a name.
--
-- Decorative cosmetics do not have this property. Two lipsticks with identical
-- text descriptions can be wrong on a face by a whole undertone, and nothing
-- in a text catalogue can say which. So shade is stored, never inferred: the
-- assistant may report a shade it was told, and must refuse to guess one.

ALTER TABLE products
    -- Volume in millilitres, or weight in grams for solids. One column rather
    -- than two: the buyer compares "сколько в банке", and the unit follows
    -- from the product type. 50 ml of cream and 50 g of clay mask are the same
    -- shelf decision.
    ADD COLUMN volume_ml numeric(10,2),

    -- Items per pack. Sheet masks arrive in fives, cotton pads in hundreds,
    -- and a reorder that ignores this orders a hundred boxes instead of one.
    ADD COLUMN unit_count integer NOT NULL DEFAULT 1,

    -- The active substances and their concentrations, read once at ingest:
    --   [{"inci": "Niacinamide", "ru": "ниацинамид", "percent": 10.0}, ...]
    --
    -- Percent is null when the label does not state one, which is most of the
    -- time. A null concentration is not zero and must never be compared as if
    -- it were: "ниацинамид, процент не указан" is a different answer from
    -- "ниацинамид 2%", and only the first is honest about what we know.
    ADD COLUMN actives jsonb NOT NULL DEFAULT '[]'::jsonb,

    -- Who it is for and what it is for. Closed vocabularies, seeded below,
    -- because a model left free to name skin types invents nine of them.
    ADD COLUMN skin_types text[] NOT NULL DEFAULT '{}',
    ADD COLUMN concerns   text[] NOT NULL DEFAULT '{}',

    -- Form factor: сыворотка, крем, гель, пенка, масло, тоник, патчи.
    -- Distinct from product_type because "увлажнение" can arrive as any of
    -- them, and the buyer usually has a preference between them.
    ADD COLUMN texture text,

    ADD COLUMN spf integer,

    -- Decorative axes. Present, never derived.
    ADD COLUMN is_decorative boolean NOT NULL DEFAULT false,
    ADD COLUMN shade         text,
    ADD COLUMN shade_family  text,
    ADD COLUMN finish        text,

    -- Fragrance family for perfume: цитрусовые, древесные, восточные.
    ADD COLUMN fragrance_family text,

    -- Period-after-opening in months: the little open-jar icon on the box.
    --
    -- Separate from a batch's expiry date. An unopened cream is good until its
    -- batch expires; an opened one until PAO runs out. A buyer asking "успею
    -- ли я её использовать" needs both numbers, and they answer different
    -- halves of the question.
    ADD COLUMN pao_months integer;

CREATE INDEX idx_products_actives    ON products USING gin (actives jsonb_path_ops);
CREATE INDEX idx_products_skin_types ON products USING gin (skin_types);
CREATE INDEX idx_products_concerns   ON products USING gin (concerns);

-- Substitution always runs inside one source and always ignores decorative
-- products, so both go in the index rather than being filtered after the scan.
CREATE INDEX idx_products_substitution
    ON products (source, product_type, is_decorative)
    WHERE deleted_at IS NULL AND stock > 0;

-- The controlled vocabulary of active substances.
--
-- INCI is the international name printed on every box, and it is the only
-- stable identifier a cosmetic ingredient has. Everything else — "витамин C",
-- "аскорбинка", "vit C" — is a local alias for it, and aliases are what buyers
-- actually type.
CREATE TABLE beauty_actives (
    inci        text PRIMARY KEY,
    name_ru     text NOT NULL,
    aliases     text[] NOT NULL DEFAULT '{}',

    -- What it does, in the words a buyer would use to ask for it.
    purpose     text NOT NULL DEFAULT '',

    -- Actives that should not be applied together, by INCI.
    --
    -- This is the one piece of cosmetic knowledge the assistant is allowed to
    -- assert, because it is a property of the chemistry and not of the person:
    -- retinol with an acid irritates whoever wears it. Anything that depends
    -- on the individual — whether it suits them, whether they will react — is
    -- a diagnosis, and the assistant does not make those.
    conflicts   text[] NOT NULL DEFAULT '{}',

    -- Typical labelled range, used to sanity-check a parsed percentage. A
    -- serum read as "ниацинамид 100%" is a parsing error, not a product, and
    -- catching it here is cheaper than catching it in a purchase order.
    min_percent numeric(5,2),
    max_percent numeric(5,2),

    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE beauty_actives IS
    'Active substances by INCI, with the aliases buyers type and the pairs that must not be combined.';

CREATE INDEX idx_beauty_actives_aliases ON beauty_actives USING gin (aliases);

-- Closed vocabularies as tables rather than enums: a new concern can be added
-- without a migration, and the enrichment cannot invent a ninth skin type.
CREATE TABLE skin_types (
    code    text PRIMARY KEY,
    name_ru text NOT NULL,
    aliases text[] NOT NULL DEFAULT '{}'
);

CREATE TABLE skin_concerns (
    code    text PRIMARY KEY,
    name_ru text NOT NULL,
    aliases text[] NOT NULL DEFAULT '{}'
);

INSERT INTO skin_types (code, name_ru, aliases) VALUES
    ('dry',         'сухая',            ARRAY['сухость', 'обезвоженная']),
    ('oily',        'жирная',           ARRAY['жирность', 'блеск']),
    ('combination', 'комбинированная',  ARRAY['комби', 'смешанная']),
    ('normal',      'нормальная',       ARRAY[]::text[]),
    ('sensitive',   'чувствительная',   ARRAY['реактивная', 'склонная к раздражению']);

INSERT INTO skin_concerns (code, name_ru, aliases) VALUES
    ('acne',         'высыпания',            ARRAY['акне', 'прыщи', 'воспаления']),
    ('pigmentation', 'пигментация',          ARRAY['пятна', 'постакне', 'неровный тон']),
    ('aging',        'возрастные изменения', ARRAY['морщины', 'упругость', 'антивозрастной']),
    ('dehydration',  'обезвоженность',       ARRAY['стянутость', 'шелушение']),
    ('redness',      'покраснения',          ARRAY['краснота', 'купероз', 'раздражение']),
    ('pores',        'расширенные поры',     ARRAY['поры', 'чёрные точки']),
    ('dullness',     'тусклость',            ARRAY['сияние', 'тусклый цвет лица']),
    ('barrier',      'нарушенный барьер',    ARRAY['защитный барьер', 'липидный барьер']);

-- The starter set of actives. Deliberately small: every entry here is a claim
-- the assistant will repeat to a buyer, so the list grows by review and not by
-- generation.
INSERT INTO beauty_actives (inci, name_ru, aliases, purpose, conflicts, min_percent, max_percent) VALUES
    ('Niacinamide',        'ниацинамид',     ARRAY['витамин b3', 'ниацин'],                  'поры, тусклость, барьер',      ARRAY[]::text[],                    2,  12),
    ('Ascorbic Acid',      'витамин C',      ARRAY['аскорбиновая кислота', 'аскорбинка'],    'тусклость, пигментация',       ARRAY['Retinol'],                   5,  20),
    ('Retinol',            'ретинол',        ARRAY['витамин a'],                             'возрастные изменения, акне',   ARRAY['Ascorbic Acid', 'Glycolic Acid', 'Salicylic Acid'], 0.1, 1),
    ('Salicylic Acid',     'салициловая кислота', ARRAY['bha', 'салицилка'],                 'высыпания, поры',              ARRAY['Retinol'],                   0.5, 2),
    ('Glycolic Acid',      'гликолевая кислота',  ARRAY['aha'],                              'тусклость, текстура',          ARRAY['Retinol'],                   3,  10),
    ('Hyaluronic Acid',    'гиалуроновая кислота', ARRAY['гиалуронка', 'ha'],                'обезвоженность',               ARRAY[]::text[],                    0.1, 2),
    ('Centella Asiatica',  'центелла',       ARRAY['cica', 'готу кола'],                     'покраснения, барьер',          ARRAY[]::text[],                    NULL, NULL),
    ('Panthenol',          'пантенол',       ARRAY['витамин b5', 'провитамин b5'],           'барьер, покраснения',          ARRAY[]::text[],                    1,  5),
    ('Ceramide NP',        'керамиды',       ARRAY['церамиды'],                              'барьер, сухость',              ARRAY[]::text[],                    NULL, NULL),
    ('Azelaic Acid',       'азелаиновая кислота', ARRAY['азелаинка'],                        'высыпания, пигментация',       ARRAY[]::text[],                    5,  20),
    ('Zinc Oxide',         'оксид цинка',    ARRAY['физический фильтр'],                     'защита от солнца',             ARRAY[]::text[],                    5,  25),
    ('Squalane',           'сквалан',        ARRAY[]::text[],                                'сухость, барьер',              ARRAY[]::text[],                    NULL, NULL);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS skin_concerns;
DROP TABLE IF EXISTS skin_types;
DROP TABLE IF EXISTS beauty_actives;

DROP INDEX IF EXISTS idx_products_substitution;
DROP INDEX IF EXISTS idx_products_concerns;
DROP INDEX IF EXISTS idx_products_skin_types;
DROP INDEX IF EXISTS idx_products_actives;

ALTER TABLE products
    DROP COLUMN IF EXISTS volume_ml,
    DROP COLUMN IF EXISTS unit_count,
    DROP COLUMN IF EXISTS actives,
    DROP COLUMN IF EXISTS skin_types,
    DROP COLUMN IF EXISTS concerns,
    DROP COLUMN IF EXISTS texture,
    DROP COLUMN IF EXISTS spf,
    DROP COLUMN IF EXISTS is_decorative,
    DROP COLUMN IF EXISTS shade,
    DROP COLUMN IF EXISTS shade_family,
    DROP COLUMN IF EXISTS finish,
    DROP COLUMN IF EXISTS fragrance_family,
    DROP COLUMN IF EXISTS pao_months;
-- +goose StatementEnd
