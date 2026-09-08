-- +goose Up
-- +goose StatementBegin

CREATE OR REPLACE FUNCTION product_core(p_name text)
RETURNS text
LANGUAGE sql
IMMUTABLE
STRICT
PARALLEL SAFE
AS $$
    SELECT lower(array_to_string((string_to_array(btrim(p_name), ' '))[1:2], ' '));
$$;

CREATE INDEX IF NOT EXISTS idx_raw_yovar_core_trgm
    ON raw_yovar USING gin (product_core(name) gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_raw_dustipharma_core_trgm
    ON raw_dustipharma USING gin (product_core(name) gin_trgm_ops);

DROP FUNCTION IF EXISTS enrich_tag_by_neighbours(smallint, int, int);

CREATE FUNCTION enrich_tag_by_neighbours(
    p_source     smallint,
    p_neighbours int,
    p_min_votes  int,
    p_min_sim    real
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
            SELECT u.source, u.ext_id, u.name, n.tag, count(*) AS votes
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
                WHERE product_core(p2.name) %% product_core(u.name)
                  AND similarity(product_core(p2.name), product_core(u.name)) >= %s
                ORDER BY similarity(product_core(p2.name), product_core(u.name)) DESC
                LIMIT %s
            ) n
            GROUP BY u.source, u.ext_id, u.name, n.tag
        ) v
        WHERE v.votes >= %s
          AND NOT EXISTS (
              SELECT 1 FROM concept_exclusions x
              WHERE x.concept = v.tag AND v.name ~* x.pattern
          )
        GROUP BY v.source, v.ext_id
        ON CONFLICT (source, ext_id) DO NOTHING
    $f$, p_source, tbl, p_source, tbl, p_source, p_min_sim, p_neighbours, p_min_votes);

    GET DIAGNOSTICS affected = ROW_COUNT;
    RETURN affected;
END;
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS enrich_tag_by_neighbours(smallint, int, int, real);
DROP INDEX IF EXISTS idx_raw_dustipharma_core_trgm;
DROP INDEX IF EXISTS idx_raw_yovar_core_trgm;
DROP FUNCTION IF EXISTS product_core(text);
-- +goose StatementEnd
