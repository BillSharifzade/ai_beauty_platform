-- name: ListProductTypes :many
SELECT name, domain, description
FROM product_types
ORDER BY name;

-- name: AddProductType :execrows
-- Reports whether the vocabulary actually grew. Within one batch the known
-- list is read once, so forty products of the same kind all propose it and
-- thirty-nine of those proposals are no-ops; logging every one of them as
-- growth says the vocabulary exploded when it did not move.
INSERT INTO product_types (name, domain, description)
VALUES (@name::text, @domain::text, @description::text)
ON CONFLICT (name) DO NOTHING;

-- name: PendingEnrichment :many
-- What the worker still has to read.
--
-- A product qualifies when it has never been read, or when its name has
-- changed since it was. Comparing against the stored hash is what makes a sync
-- that touches ten thousand rows cost ten model calls instead of ten thousand.
SELECT id, ext_id, name
FROM products
WHERE source = @source_id::smallint
  AND deleted_at IS NULL
  AND (enrich_hash IS NULL OR enrich_hash IS DISTINCT FROM md5(name))
ORDER BY id
LIMIT @row_limit::int;

-- name: CountPendingEnrichment :one
SELECT count(*)::bigint
FROM products
WHERE source = @source_id::smallint
  AND deleted_at IS NULL
  AND (enrich_hash IS NULL OR enrich_hash IS DISTINCT FROM md5(name));

-- name: SaveProductStructure :exec
-- The structure and the hash are written together on purpose: a row whose hash
-- says it was read must actually carry what was read, or the worker will skip
-- it forever.
UPDATE products
SET product_type = nullif(@product_type::text, ''),
    qualifiers   = @qualifiers::text[],
    brand        = nullif(@brand::text, ''),
    domain       = nullif(@domain::text, ''),
    canonical    = nullif(@canonical::text, ''),
    enrich_hash  = md5(name),
    enriched_at  = now()
WHERE id = @id::bigint;

-- name: SaveProductEmbedding :exec
UPDATE products
SET embedding = @embedding::vector
WHERE id = @id::bigint;

-- name: EnrichmentCoverage :one
SELECT
    count(*)::bigint                                              AS live,
    count(*) FILTER (WHERE enrich_hash IS NOT NULL)::bigint       AS enriched,
    count(*) FILTER (WHERE product_type IS NOT NULL)::bigint      AS typed,
    count(*) FILTER (WHERE embedding IS NOT NULL)::bigint         AS embedded,
    count(DISTINCT product_type)::bigint                          AS types
FROM products
WHERE source = @source_id::smallint AND deleted_at IS NULL;

-- name: DomainOfProducts :many
-- Which domains a set of candidate products belong to. Used to drop a
-- candidate that answers the words of a request but belongs to another shelf
-- of the world entirely.
SELECT ext_id, coalesce(domain, '') AS domain, coalesce(product_type, '') AS product_type
FROM products
WHERE source = @source_id::smallint
  AND ext_id = ANY (@ext_ids::text[]);

-- name: NearestByEmbedding :many
-- Semantic neighbours of a request inside one shop.
--
-- The distance is bounded rather than left open: an unbounded nearest-neighbour
-- search always returns something, and the nearest product to a request the
-- shop cannot answer is still a wrong answer.
SELECT
    p.ext_id,
    p.name,
    p.price,
    p.stock,
    p.is_rx,
    coalesce(p.domain, '')       AS domain,
    coalesce(p.product_type, '') AS product_type,
    (1 - (p.embedding <=> @query::vector))::float8 AS similarity
FROM products p
WHERE p.source = @source_id::smallint
  AND p.deleted_at IS NULL
  AND p.stock > 0
  AND (NOT @exclude_rx::bool OR NOT p.is_rx)
  AND p.embedding IS NOT NULL
  AND (@domain::text = '' OR p.domain IS NULL OR p.domain = @domain::text)
  AND (1 - (p.embedding <=> @query::vector)) >= @min_similarity::float8
ORDER BY p.embedding <=> @query::vector
LIMIT @row_limit::int;

-- name: SampleCanonical :many
SELECT name, coalesce(canonical, '') AS canonical, coalesce(product_type, '') AS product_type
FROM products
WHERE source = @source_id::smallint
  AND deleted_at IS NULL
  AND canonical IS NOT NULL
ORDER BY id
LIMIT @row_limit::int;

-- name: ProductsMatchingName :many
-- Products whose name contains a fragment, with whatever structure has been
-- read for them. Used by the evals to tell "not read yet" from "read wrong":
-- a domain gate that lets an unread product through is behaving correctly, and
-- an eval that could not see the difference would report the wrong one.
SELECT name, coalesce(domain, '') AS domain, coalesce(product_type, '') AS product_type
FROM products
WHERE source = @source_id::smallint
  AND deleted_at IS NULL
  AND name ILIKE '%' || @fragment::text || '%'
ORDER BY id
LIMIT @row_limit::int;

-- name: PendingTranslation :many
-- Distinct names still waiting for their Tajik reading.
--
-- Grouped by name rather than listed by id, and that is the whole economy of
-- this pass. This catalogue holds 4,460 rows and 824 distinct names: the same
-- product sits on five shelves under one string, and its translation is a
-- property of the string, not of the shelf. Reading it once per name instead
-- of once per row is a fifth of the model calls for exactly the same result.
SELECT name
FROM products
WHERE source = @source_id::smallint
  AND deleted_at IS NULL
  AND (tg_hash IS NULL OR tg_hash IS DISTINCT FROM md5(name))
GROUP BY name
ORDER BY name
LIMIT @row_limit::int;

-- name: CountPendingTranslation :one
SELECT count(DISTINCT name)::bigint
FROM products
WHERE source = @source_id::smallint
  AND deleted_at IS NULL
  AND (tg_hash IS NULL OR tg_hash IS DISTINCT FROM md5(name));

-- name: SaveProductTajik :execrows
-- Written by name, across every shop that stocks it, for the same reason the
-- queue is grouped by name: one string has one translation. Scoping this to a
-- source would leave the other four shelves to be read again, at four times
-- the cost, to arrive at the identical four answers.
--
-- The hash is written even when the model returned nothing usable, so a name
-- it cannot render does not come back on every tick forever. NULLIF keeps the
-- column honest about that: no translation is NULL, and the prose falls back
-- to the Russian name, which is what the price tag says.
UPDATE products
SET name_tg    = nullif(@name_tg::text, ''),
    purpose_tg = nullif(@purpose_tg::text, ''),
    tg_hash    = md5(name)
WHERE name = @name::text
  AND deleted_at IS NULL;

-- name: TranslationCoverage :one
SELECT
    count(*)::bigint                                        AS live,
    count(*) FILTER (WHERE name_tg IS NOT NULL)::bigint     AS named
FROM products
WHERE source = @source_id::smallint AND deleted_at IS NULL;
