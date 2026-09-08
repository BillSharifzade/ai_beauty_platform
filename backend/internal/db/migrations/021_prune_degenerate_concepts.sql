-- +goose Up
-- +goose StatementBegin

-- The vocabulary was written by a model over twelve unattended rounds and
-- nothing checked what it produced. This removes the entries that were never
-- usable; storeConcepts now rejects their like on the way in.
--
-- Only what is demonstrably broken goes. "muка" is left alone despite the two
-- alphabets in its name: it carries thirty-six products and its alias "мука"
-- resolves them correctly, so renaming it would cost a working search to buy
-- a tidier key.

-- "порошок" is not a name for a thing. It named washing powder here and
-- medicine in the pharmacy, and the concept behind it tagged nothing at all,
-- so every request that reached it fell through to a text search and came back
-- with whichever powder ranked first. Asking for mustard powder was answered
-- with laundry detergent.
DELETE FROM concepts WHERE name = 'powder';

-- "mosh" is a fragment. Its patterns were 'бора', 'дорожка', 'мягкий' and
-- 'мох' — moss — under a description about floor coverings.
UPDATE products
SET tags = array_remove(tags, 'mosh')
WHERE 'mosh' = ANY (tags);

DELETE FROM concepts WHERE name = 'mosh';

-- Three concepts for one rug, none of them tagging anything, with the word
-- "ковёр" pointing at whichever round wrote last. Their words move to the one
-- with a usable name.
INSERT INTO concept_aliases (alias, concept)
SELECT a.alias, 'kover'
FROM concept_aliases a
WHERE a.concept IN ('kovr', 'kovyr')
  AND EXISTS (SELECT 1 FROM concepts c WHERE c.name = 'kover')
ON CONFLICT (alias) DO NOTHING;

INSERT INTO concept_rules (concept, source, pattern)
SELECT 'kover', r.source, r.pattern
FROM concept_rules r
WHERE r.concept IN ('kovr', 'kovyr')
  AND EXISTS (SELECT 1 FROM concepts c WHERE c.name = 'kover')
ON CONFLICT (concept, source, pattern) DO NOTHING;

UPDATE products
SET tags = array_remove(array_remove(tags, 'kovr'), 'kovyr')
WHERE tags && ARRAY['kovr', 'kovyr'];

DELETE FROM concepts WHERE name IN ('kovr', 'kovyr');

-- The concept keeps its ninety products and its specific words. Only the bare
-- ones go: "масло" names products in three different concepts here, which is
-- the definition of a shelf rather than a product. "растительное масло" and
-- "оливковое масло" both still resolve, and they are what a person types.
DELETE FROM concept_aliases WHERE alias IN ('масло', 'масла') AND concept = 'maslo';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

INSERT INTO concepts (name, description) VALUES
    ('powder', 'Порошки для приготовления растворов или паст.'),
    ('mosh',   'Покрытия для полов, которые помогают смягчить шаг.'),
    ('kovr',   'Ковры для декорирования и комфорта.'),
    ('kovyr',  'Ковры для создания уюта в разных помещениях.')
ON CONFLICT (name) DO NOTHING;

INSERT INTO concept_aliases (alias, concept) VALUES
    ('порошок', 'powder'), ('порошки', 'powder'),
    ('мягкий пол', 'mosh'), ('бордюр', 'mosh'), ('толстый ковер', 'mosh'),
    ('шерстяной ковёр', 'kovr'), ('ковёр 2х3', 'kovr'),
    ('ковры', 'kovyr'), ('ковровые покрытия', 'kovyr'),
    ('масло', 'maslo'), ('масла', 'maslo')
ON CONFLICT (alias) DO NOTHING;

INSERT INTO concept_rules (concept, source, pattern) VALUES
    ('powder', 1, 'порошк'),
    ('mosh', 1, 'бора'), ('mosh', 1, 'дорожка'),
    ('mosh', 1, 'мягкий'), ('mosh', 1, 'мох'),
    ('kovyr', 3, 'ковер'), ('kovyr', 3, 'ковры')
ON CONFLICT (concept, source, pattern) DO NOTHING;

-- +goose StatementEnd
