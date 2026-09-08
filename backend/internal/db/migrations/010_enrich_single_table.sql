-- +goose Up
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

CREATE OR REPLACE FUNCTION enrich_tag_by_neighbours(
    p_source     smallint,
    p_neighbours int,
    p_min_votes  int,
    p_min_sim    real
)
RETURNS bigint
LANGUAGE plpgsql
AS $$
DECLARE
    affected bigint;
BEGIN
    UPDATE products
    SET tags = '{}'
    WHERE source = p_source AND tags_origin = 'neighbour';

    WITH untagged AS (
        SELECT id, name
        FROM products
        WHERE source = p_source
          AND deleted_at IS NULL
          AND cardinality(tags) = 0
    ),
    votes AS (
        SELECT u.id, u.name, n.tag, count(*) AS votes
        FROM untagged u
        CROSS JOIN LATERAL (
            SELECT unnest(p2.tags) AS tag
            FROM products p2
            WHERE p2.source = p_source
              AND p2.tags_origin = 'rule'
              AND cardinality(p2.tags) > 0
              AND product_core(p2.name) % product_core(u.name)
              AND similarity(product_core(p2.name), product_core(u.name)) >= p_min_sim
            ORDER BY similarity(product_core(p2.name), product_core(u.name)) DESC
            LIMIT p_neighbours
        ) n
        GROUP BY u.id, u.name, n.tag
    ),
    accepted AS (
        SELECT v.id, array_agg(DISTINCT v.tag) AS concepts
        FROM votes v
        WHERE v.votes >= p_min_votes
          AND NOT EXISTS (
              SELECT 1 FROM concept_exclusions x
              WHERE x.concept = v.tag AND v.name ~* x.pattern
          )
        GROUP BY v.id
    )
    UPDATE products p
    SET tags        = a.concepts,
        tags_origin = 'neighbour'
    FROM accepted a
    WHERE p.id = a.id;

    GET DIAGNOSTICS affected = ROW_COUNT;
    RETURN affected;
END;
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS enrich_tag_by_neighbours(smallint, int, int, real);
DROP FUNCTION IF EXISTS enrich_apply_rules(smallint);
-- +goose StatementEnd
