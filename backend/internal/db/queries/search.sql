-- name: SearchProductsByTag :many
SELECT
    p.source,
    p.ext_id,
    p.name,
    p.price,
    p.stock,
    p.is_rx
FROM products p
WHERE p.source = @source
  AND p.deleted_at IS NULL
  AND p.stock > 0
  AND (NOT @exclude_rx::bool OR NOT p.is_rx)
  -- The domain boundary. A product that has not been read yet has no domain
  -- and is never excluded by it: the gate has to be invisible until the
  -- worker has been round, or switching it on would empty the shop.
  AND (@domain::text = '' OR p.domain IS NULL OR p.domain = @domain::text)
  AND p.tags && (
        SELECT COALESCE(array_agg(a.concept), '{}')
        FROM concept_aliases a
        WHERE a.alias = ANY (
            SELECT lower(btrim(t)) FROM unnest(@terms::text[]) AS t
        )
      )
ORDER BY p.price ASC
LIMIT @row_limit;

-- name: SearchProductsFTS :many
WITH q AS (
    SELECT string_agg(plainto_tsquery('russian', t)::text, ' | ')::tsquery AS query
    FROM unnest(@terms::text[]) AS t
    WHERE btrim(t) <> ''
      AND plainto_tsquery('russian', t)::text <> ''
)
SELECT
    p.source,
    p.ext_id,
    p.name,
    p.price,
    p.stock,
    p.is_rx,
    ts_rank(to_tsvector('russian', p.search_text), q.query) AS rank_score
FROM products p, q
WHERE q.query IS NOT NULL
  AND p.source = @source
  AND p.deleted_at IS NULL
  AND p.stock > 0
  AND (NOT @exclude_rx::bool OR NOT p.is_rx)
  AND (@domain::text = '' OR p.domain IS NULL OR p.domain = @domain::text)
  AND to_tsvector('russian', p.search_text) @@ q.query
ORDER BY rank_score DESC, p.price ASC
LIMIT @row_limit;
