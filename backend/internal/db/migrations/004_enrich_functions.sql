-- +goose Up
-- +goose StatementBegin

CREATE OR REPLACE FUNCTION enrich_apply_rules(p_source smallint)
RETURNS bigint
LANGUAGE plpgsql
AS $$
DECLARE
    affected bigint;
BEGIN
    DELETE FROM product_enrichment
    WHERE source = p_source AND origin = 'rule';

    INSERT INTO product_enrichment (source, ext_id, tags, origin, updated_at)
    SELECT
        p.source,
        p.ext_id,
        array_agg(DISTINCT r.concept),
        'rule',
        now()
    FROM products_v p
    JOIN concept_rules r
      ON (r.source IS NULL OR r.source = p.source)
     AND p.name ~* r.pattern
    WHERE p.source = p_source
    GROUP BY p.source, p.ext_id
    ON CONFLICT (source, ext_id) DO UPDATE
    SET tags       = EXCLUDED.tags,
        origin     = 'rule',
        updated_at = now();

    GET DIAGNOSTICS affected = ROW_COUNT;
    RETURN affected;
END;
$$;

CREATE OR REPLACE FUNCTION enrich_tag_by_neighbours(
    p_source     smallint,
    p_neighbours int,
    p_min_votes  int
)
RETURNS bigint
LANGUAGE plpgsql
AS $$
DECLARE
    affected bigint;
BEGIN
    DELETE FROM product_enrichment
    WHERE source = p_source AND origin = 'neighbour';

    INSERT INTO product_enrichment (source, ext_id, tags, origin, updated_at)
    SELECT
        v.source,
        v.ext_id,
        array_agg(DISTINCT v.tag),
        'neighbour',
        now()
    FROM (
        SELECT
            u.source,
            u.ext_id,
            n.tag,
            count(*) AS votes
        FROM (
            SELECT p.source, p.ext_id, p.name
            FROM products_v p
            LEFT JOIN product_enrichment e
                   ON e.source = p.source AND e.ext_id = p.ext_id
            WHERE p.source = p_source
              AND e.source IS NULL
        ) u
        CROSS JOIN LATERAL (
            SELECT unnest(e.tags) AS tag
            FROM products_v p2
            JOIN product_enrichment e
              ON e.source = p2.source AND e.ext_id = p2.ext_id
            WHERE p2.source = u.source
              AND e.origin = 'rule'
              AND p2.name % u.name
            ORDER BY similarity(p2.name, u.name) DESC
            LIMIT p_neighbours
        ) n
        GROUP BY u.source, u.ext_id, n.tag
    ) v
    WHERE v.votes >= p_min_votes
    GROUP BY v.source, v.ext_id
    ON CONFLICT (source, ext_id) DO NOTHING;

    GET DIAGNOSTICS affected = ROW_COUNT;
    RETURN affected;
END;
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS enrich_tag_by_neighbours(smallint, int, int);
DROP FUNCTION IF EXISTS enrich_apply_rules(smallint);
-- +goose StatementEnd
