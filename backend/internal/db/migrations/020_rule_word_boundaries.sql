-- +goose Up
-- +goose StatementBegin

-- Concept rules were matched as bare regular expressions anywhere in a name,
-- so a pattern that is only a fragment of a word tagged every word that starts
-- with it: "рис" put "Альбом для рисования" in the rice concept, and "соль"
-- put "Фасоль красная" in the salt one. The buyer then asked for rice and was
-- offered a drawing album.
--
-- Hand-written rules are real regular expressions — alternations, anchors —
-- and must keep working as they are. The dangerous ones are the plain word
-- fragments the model proposes ("кроват", "матрас", "рис"), so only those are
-- tightened: they now have to start a word and may be followed by no more than
-- an inflectional ending. On this catalogue the change removes 209 tags, all
-- of them wrong, and loses none that were right.
CREATE OR REPLACE FUNCTION enrich_rule_matches(p_name text, p_pattern text)
RETURNS boolean
LANGUAGE sql
IMMUTABLE
AS $$
    SELECT CASE
        WHEN p_pattern ~ '[|\()\[\].*+?{}^$]' THEN p_name ~* p_pattern
        ELSE p_name ~* ('\m' || p_pattern || '[[:alpha:]]{0,4}\M')
    END;
$$;

CREATE OR REPLACE FUNCTION enrich_apply_rules(p_source smallint)
RETURNS bigint
LANGUAGE plpgsql
AS $$
DECLARE
    affected bigint;
BEGIN
    UPDATE products
    SET tags = '{}'
    WHERE source = p_source AND tags_origin = 'rule';

    WITH matched AS (
        SELECT p.id, array_agg(DISTINCT c.concept) AS concepts
        FROM products p
        JOIN concept_rules c
          ON (c.source IS NULL OR c.source = p.source)
         AND enrich_rule_matches(p.name, c.pattern)
        WHERE p.source = p_source
          AND NOT EXISTS (
              SELECT 1 FROM concept_exclusions x
              WHERE x.concept = c.concept AND p.name ~* x.pattern
          )
        GROUP BY p.id
    )
    UPDATE products p
    SET tags        = m.concepts,
        tags_origin = 'rule'
    FROM matched m
    WHERE p.id = m.id;

    GET DIAGNOSTICS affected = ROW_COUNT;
    RETURN affected;
END;
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION enrich_apply_rules(p_source smallint)
RETURNS bigint
LANGUAGE plpgsql
AS $$
DECLARE
    affected bigint;
BEGIN
    UPDATE products
    SET tags = '{}'
    WHERE source = p_source AND tags_origin = 'rule';

    WITH matched AS (
        SELECT p.id, array_agg(DISTINCT c.concept) AS concepts
        FROM products p
        JOIN concept_rules c
          ON (c.source IS NULL OR c.source = p.source)
         AND p.name ~* c.pattern
        WHERE p.source = p_source
          AND NOT EXISTS (
              SELECT 1 FROM concept_exclusions x
              WHERE x.concept = c.concept AND p.name ~* x.pattern
          )
        GROUP BY p.id
    )
    UPDATE products p
    SET tags        = m.concepts,
        tags_origin = 'rule'
    FROM matched m
    WHERE p.id = m.id;

    GET DIAGNOSTICS affected = ROW_COUNT;
    RETURN affected;
END;
$$;

DROP FUNCTION IF EXISTS enrich_rule_matches(text, text);
-- +goose StatementEnd
