-- +goose Up
-- +goose StatementBegin

CREATE OR REPLACE FUNCTION enrich_tag_by_neighbours(
    p_source     smallint,
    p_neighbours int,
    p_min_votes  int
)
RETURNS bigint
LANGUAGE plpgsql
AS $$
DECLARE
    tbl      text;
    affected bigint;
BEGIN
    tbl := CASE p_source
               WHEN 1 THEN 'raw_yovar'
               WHEN 2 THEN 'raw_dustipharma'
           END;

    IF tbl IS NULL THEN
        RAISE EXCEPTION 'unknown source %', p_source;
    END IF;

    DELETE FROM product_enrichment
    WHERE source = p_source AND origin = 'neighbour';

    EXECUTE format($f$
        INSERT INTO product_enrichment (source, ext_id, tags, origin, updated_at)
        SELECT v.source, v.ext_id, array_agg(DISTINCT v.tag), 'neighbour', now()
        FROM (
            SELECT u.source, u.ext_id, n.tag, count(*) AS votes
            FROM (
                SELECT %L::smallint AS source, r.id AS ext_id, r.name
                FROM %I r
                LEFT JOIN product_enrichment e
                       ON e.source = %L::smallint AND e.ext_id = r.id
                WHERE e.ext_id IS NULL
            ) u
            CROSS JOIN LATERAL (
                SELECT unnest(e2.tags) AS tag
                FROM %I p2
                JOIN product_enrichment e2
                  ON e2.source = %L::smallint AND e2.ext_id = p2.id
                 AND e2.origin = 'rule'
                WHERE p2.name %% u.name
                ORDER BY similarity(p2.name, u.name) DESC
                LIMIT %s
            ) n
            GROUP BY u.source, u.ext_id, n.tag
        ) v
        WHERE v.votes >= %s
        GROUP BY v.source, v.ext_id
        ON CONFLICT (source, ext_id) DO NOTHING
    $f$, p_source, tbl, p_source, tbl, p_source, p_neighbours, p_min_votes);

    GET DIAGNOSTICS affected = ROW_COUNT;
    RETURN affected;
END;
$$;

CREATE OR REPLACE FUNCTION enrich_apply_rules(p_source smallint)
RETURNS bigint
LANGUAGE plpgsql
AS $$
DECLARE
    tbl      text;
    affected bigint;
BEGIN
    tbl := CASE p_source
               WHEN 1 THEN 'raw_yovar'
               WHEN 2 THEN 'raw_dustipharma'
           END;

    IF tbl IS NULL THEN
        RAISE EXCEPTION 'unknown source %', p_source;
    END IF;

    DELETE FROM product_enrichment
    WHERE source = p_source AND origin = 'rule';

    EXECUTE format($f$
        INSERT INTO product_enrichment (source, ext_id, tags, origin, updated_at)
        SELECT %L::smallint, r.id, array_agg(DISTINCT c.concept), 'rule', now()
        FROM %I r
        JOIN concept_rules c
          ON (c.source IS NULL OR c.source = %L::smallint)
         AND r.name ~* c.pattern
        GROUP BY r.id
        ON CONFLICT (source, ext_id) DO UPDATE
        SET tags       = EXCLUDED.tags,
            origin     = 'rule',
            updated_at = now()
    $f$, p_source, tbl, p_source);

    GET DIAGNOSTICS affected = ROW_COUNT;
    RETURN affected;
END;
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- +goose StatementEnd
