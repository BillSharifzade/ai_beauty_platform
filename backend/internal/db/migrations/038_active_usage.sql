-- +goose Up
-- +goose StatementBegin

-- How an active is used, and how carefully.
--
-- Until now the assistant could say what a substance is FOR and which pairs
-- must not be layered, and nothing at all about the question buyers actually
-- ask first: когда наносить, как часто, в каком порядке. That answer was
-- either missing or improvised by the model, and an improvised "ретинол можно
-- каждый день" is the kind of advice that costs someone a week of irritation.
--
-- These three columns are the same class of claim as `conflicts` above them,
-- and they belong here for the same reason 025 gave: this is a property of the
-- chemistry, not of the person. "Ретинол наносят вечером, 2–3 раза в неделю"
-- is true of the molecule for everyone who uses it. "Вам нужен ретинол три
-- раза в неделю" is a prescription, and nothing in this system may write one.
--
-- So the seeds below are deliberately textbook-level: what the manufacturer
-- prints on the box, and nothing that depends on who is holding it. Anything
-- finer than that is a consultation with a dermatologist, not a column.
ALTER TABLE beauty_actives
    -- When in the day this belongs. 'any' is a real answer, not a null: a
    -- humectant genuinely has no preferred half of the day, and saying so is
    -- different from not knowing.
    ADD COLUMN usage_time text NOT NULL DEFAULT 'any'
        CHECK (usage_time IN ('morning', 'evening', 'any')),

    -- How often, in Russian, as a buyer would hear it. Free text rather than a
    -- number because "каждое утро" and "2–3 раза в неделю" are not the same
    -- kind of quantity, and flattening them into days-per-week would lose the
    -- half of the answer that says WHICH days.
    ADD COLUMN usage_frequency text NOT NULL DEFAULT '',

    -- One short constraint on application: what it goes on, what it goes
    -- under, what to do about the first weeks. Empty when the label says
    -- nothing special, and an empty string here must be reported as "не
    -- указано" rather than filled in by a model.
    ADD COLUMN usage_note text NOT NULL DEFAULT '',

    -- Whether this is an active a person builds up to rather than starts on.
    --
    -- The routine builder already knew this list — as four INCI strings in
    -- a Go file, directly under a comment explaining that this table is the
    -- source of truth for exactly this kind of claim. The comment was right and
    -- the code was not; this column settles it.
    ADD COLUMN strong boolean NOT NULL DEFAULT false;

COMMENT ON COLUMN beauty_actives.strong IS
    'Actives that are introduced gradually rather than used daily from the start.';

UPDATE beauty_actives SET usage_time = 'evening',
       usage_frequency = '2–3 раза в неделю на ночь',
       usage_note = 'начинать с низкой концентрации и с одного раза в неделю, наносить на сухую кожу; утром после него нужен SPF',
       strong = true
 WHERE inci = 'Retinol';

UPDATE beauty_actives SET usage_time = 'evening',
       usage_frequency = '1–2 раза в неделю вечером',
       usage_note = 'наносить на сухую кожу, не совмещать с другими кислотами в тот же вечер; утром после него нужен SPF',
       strong = true
 WHERE inci = 'Glycolic Acid';

UPDATE beauty_actives SET usage_time = 'evening',
       usage_frequency = '2–3 раза в неделю вечером',
       usage_note = 'не совмещать с другими кислотами в тот же вечер',
       strong = true
 WHERE inci = 'Salicylic Acid';

UPDATE beauty_actives SET usage_time = 'morning',
       usage_frequency = 'ежедневно утром',
       usage_note = 'наносить на сухую кожу до крема; на свету окисляется, поэтому упаковку держать закрытой',
       strong = true
 WHERE inci = 'Ascorbic Acid';

UPDATE beauty_actives SET usage_time = 'any',
       usage_frequency = 'ежедневно, утром и вечером',
       usage_note = 'сочетается с большинством средств, отдельных условий нет'
 WHERE inci = 'Niacinamide';

UPDATE beauty_actives SET usage_time = 'any',
       usage_frequency = 'ежедневно, утром и вечером',
       usage_note = 'наносить на влажную кожу и сразу закрывать кремом, иначе работает наоборот'
 WHERE inci = 'Hyaluronic Acid';

UPDATE beauty_actives SET usage_time = 'any',
       usage_frequency = 'ежедневно'
 WHERE inci = 'Centella Asiatica';

UPDATE beauty_actives SET usage_time = 'any',
       usage_frequency = 'ежедневно'
 WHERE inci = 'Panthenol';

UPDATE beauty_actives SET usage_time = 'any',
       usage_frequency = 'ежедневно',
       usage_note = 'наносить последним слоем ухода'
 WHERE inci = 'Ceramide NP';

UPDATE beauty_actives SET usage_time = 'any',
       usage_frequency = 'ежедневно',
       usage_note = 'наносить последним слоем ухода, поверх крема'
 WHERE inci = 'Squalane';

UPDATE beauty_actives SET usage_time = 'any',
       usage_frequency = 'ежедневно, утром или вечером',
       usage_note = 'первые недели через день'
 WHERE inci = 'Azelaic Acid';

UPDATE beauty_actives SET usage_time = 'morning',
       usage_frequency = 'каждое утро, на солнце обновлять каждые 2–3 часа',
       usage_note = 'наносить последним слоем ухода, до макияжа'
 WHERE inci = 'Zinc Oxide';

-- Benzoyl peroxide, and the pair it makes with retinol.
--
-- 025 set the growth policy for this table in as many words: every row is a
-- claim the assistant will repeat to a buyer, so the list grows by review and
-- not by generation. This is one row, added by review, and it is here because
-- the prompt above it was changed at the same time to stop treating an absent
-- pair as an endorsement — and the most cited пара in the whole domain was
-- absent.
--
-- Benzoyl peroxide oxidises retinol: applied in the same layer each mostly
-- cancels the other, and the irritation of both remains. That is a property of
-- the two molecules, which is the only kind of claim this table carries.
INSERT INTO beauty_actives
    (inci, name_ru, aliases, purpose, conflicts, min_percent, max_percent,
     usage_time, usage_frequency, usage_note, strong)
VALUES
    ('Benzoyl Peroxide', 'бензоила пероксид',
     ARRAY['бензоил пероксид', 'бпо', 'benzoyl'],
     'высыпания',
     ARRAY['Retinol'],
     2.5, 10,
     'evening',
     'начиная с 1 раза в 2–3 дня вечером',
     'наносить точечно или тонким слоем на сухую кожу; обесцвечивает ткань — полотенце и наволочка выцветут',
     true)
ON CONFLICT (inci) DO NOTHING;

-- The pair is stated from both sides. The join that reads conflicts orders the
-- two INCI names and requires a < b, so a one-sided row is found only half the
-- time — depending on which of the two the buyer happened to name first.
UPDATE beauty_actives
   SET conflicts = array_append(conflicts, 'Benzoyl Peroxide')
 WHERE inci = 'Retinol'
   AND NOT ('Benzoyl Peroxide' = ANY (conflicts));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

UPDATE beauty_actives
   SET conflicts = array_remove(conflicts, 'Benzoyl Peroxide')
 WHERE inci = 'Retinol';

DELETE FROM beauty_actives WHERE inci = 'Benzoyl Peroxide';

ALTER TABLE beauty_actives
    DROP COLUMN IF EXISTS strong,
    DROP COLUMN IF EXISTS usage_note,
    DROP COLUMN IF EXISTS usage_frequency,
    DROP COLUMN IF EXISTS usage_time;

-- +goose StatementEnd
