-- name: CreateSource :one
INSERT INTO sources (code, name, category, description, disclaimer, exclude_rx, status, owner_id)
VALUES (
    @code::text,
    @name::text,
    @category::text,
    @description::text,
    @disclaimer::text,
    @exclude_rx::boolean,
    @status::source_status,
    sqlc.narg('owner_id')::bigint
)
RETURNING id, code, name, category, description, disclaimer, exclude_rx, status, owner_id, created_at, updated_at;

-- name: UpdateSource :one
UPDATE sources
SET name        = @name::text,
    category    = @category::text,
    description = @description::text,
    disclaimer  = @disclaimer::text,
    exclude_rx  = @exclude_rx::boolean,
    status      = @status::source_status,
    updated_at  = now()
WHERE id = @id::smallint
RETURNING id, code, name, category, description, disclaimer, exclude_rx, status, owner_id, created_at, updated_at;

-- name: GetSource :one
SELECT id, code, name, category, description, disclaimer, exclude_rx, status, owner_id, created_at, updated_at
FROM sources
WHERE id = @id::smallint;

-- name: DeleteSource :execrows
DELETE FROM sources WHERE id = @id::smallint;

-- name: UpsertSourceConnection :one
INSERT INTO source_connections (source_id, kind, secret, settings, sync_interval_seconds)
VALUES (
    @source_id::smallint,
    @kind::connection_kind,
    sqlc.narg('secret')::bytea,
    @settings::jsonb,
    @sync_interval_seconds::int
)
ON CONFLICT (source_id) DO UPDATE
SET kind                  = EXCLUDED.kind,
    -- A null secret means "keep what is stored": the admin panel never sends
    -- the credential back, so an edit of the settings must not erase it.
    secret                = COALESCE(EXCLUDED.secret, source_connections.secret),
    settings              = EXCLUDED.settings,
    sync_interval_seconds = EXCLUDED.sync_interval_seconds,
    updated_at            = now()
RETURNING source_id, kind, secret, settings, sync_interval_seconds, created_at, updated_at;

-- name: GetSourceConnection :one
SELECT source_id, kind, secret, settings, sync_interval_seconds, created_at, updated_at
FROM source_connections
WHERE source_id = @source_id::smallint;

-- name: ListSourceConnections :many
SELECT source_id, kind, secret, settings, sync_interval_seconds, created_at, updated_at
FROM source_connections
ORDER BY source_id;

-- name: GetSyncState :one
SELECT source_id, payload_hash, last_run_at, last_ok_at, last_error,
       rows_seen, rows_inserted, rows_updated, rows_deleted
FROM source_sync_state
WHERE source_id = @source_id::smallint;

-- name: ListSyncStates :many
SELECT source_id, payload_hash, last_run_at, last_ok_at, last_error,
       rows_seen, rows_inserted, rows_updated, rows_deleted
FROM source_sync_state
ORDER BY source_id;

-- name: SaveSyncState :exec
INSERT INTO source_sync_state (
    source_id, payload_hash, last_run_at, last_ok_at, last_error,
    rows_seen, rows_inserted, rows_updated, rows_deleted
)
VALUES (
    @source_id::smallint,
    @payload_hash::text,
    now(),
    sqlc.narg('last_ok_at')::timestamptz,
    @last_error::text,
    @rows_seen::bigint,
    @rows_inserted::bigint,
    @rows_updated::bigint,
    @rows_deleted::bigint
)
ON CONFLICT (source_id) DO UPDATE
SET payload_hash  = EXCLUDED.payload_hash,
    last_run_at   = EXCLUDED.last_run_at,
    last_ok_at    = COALESCE(EXCLUDED.last_ok_at, source_sync_state.last_ok_at),
    last_error    = EXCLUDED.last_error,
    rows_seen     = EXCLUDED.rows_seen,
    rows_inserted = EXCLUDED.rows_inserted,
    rows_updated  = EXCLUDED.rows_updated,
    rows_deleted  = EXCLUDED.rows_deleted;

-- name: RecordSyncRun :one
INSERT INTO sync_runs (
    source_id, status, started_at, finished_at,
    rows_seen, rows_inserted, rows_updated, rows_deleted, error
)
VALUES (
    @source_id::smallint,
    @status::sync_status,
    @started_at::timestamptz,
    now(),
    @rows_seen::bigint,
    @rows_inserted::bigint,
    @rows_updated::bigint,
    @rows_deleted::bigint,
    @error::text
)
RETURNING id;

-- name: ListSyncRuns :many
SELECT id, source_id, status, started_at, finished_at,
       rows_seen, rows_inserted, rows_updated, rows_deleted, error
FROM sync_runs
WHERE source_id = @source_id::smallint
ORDER BY started_at DESC
LIMIT @row_limit::int;

-- name: CountSourceProducts :one
SELECT
    count(*) FILTER (WHERE deleted_at IS NULL)::bigint AS live,
    count(*) FILTER (WHERE deleted_at IS NULL AND cardinality(tags) > 0)::bigint AS tagged,
    count(*) FILTER (WHERE deleted_at IS NOT NULL)::bigint AS retired
FROM products
WHERE source = @source_id::smallint;

-- name: BrowseProducts :many
-- @missing_ingredients narrows the page to the products nobody has typed a
-- label into yet. It is the working queue for whoever is filling them in, and
-- it has to be a filter rather than a sort: a shop with four thousand
-- products and forty labels typed would otherwise hide the whole job on
-- page eighty.
SELECT id, source, ext_id, name, price, stock, is_rx, tags, deleted_at, synced_at,
       COALESCE(ingredients, '') AS ingredients,
       COALESCE(image_url, '') AS image_url,
       COALESCE(brand, '') AS brand,
       COALESCE(product_type, '') AS product_type
FROM products
WHERE source = ANY(@sources::smallint[])
  AND (@include_deleted::boolean OR deleted_at IS NULL)
  AND (@term::text = '' OR name ILIKE '%' || @term::text || '%')
  AND (NOT @missing_ingredients::boolean
       OR ingredients IS NULL OR btrim(ingredients) = '')
ORDER BY name
LIMIT @row_limit::int OFFSET @row_offset::int;

-- name: CountBrowseProducts :one
SELECT count(*)::bigint
FROM products
WHERE source = ANY(@sources::smallint[])
  AND (@include_deleted::boolean OR deleted_at IS NULL)
  AND (@term::text = '' OR name ILIKE '%' || @term::text || '%')
  AND (NOT @missing_ingredients::boolean
       OR ingredients IS NULL OR btrim(ingredients) = '');

-- name: SetProductIngredients :one
-- The scope is in the WHERE clause on purpose.
--
-- A product id arrives from a browser, and the only thing standing between it
-- and any row in the table is this line. Checking access first and then
-- updating by id alone would be the same code with a window between the two
-- statements; here there is no window, and an id outside the caller's shops
-- returns no row rather than a silent success.
UPDATE products
--
-- synced_at is deliberately left alone: it records when the importer last saw
-- this row, and a person typing a label is not a sync. Moving it would make
-- the next importer's «что изменилось с прошлого раза» lie.
SET ingredients = NULLIF(btrim(@ingredients::text), '')
WHERE id = @id::bigint
  AND source = ANY(@sources::smallint[])
RETURNING id, source, ext_id, name, price, stock, is_rx, tags, deleted_at,
          COALESCE(ingredients, '') AS ingredients;

-- name: ListUsers :many
SELECT u.id, u.phone, u.name, u.role, u.created_at,
       (SELECT count(*) FROM admin_source_access a WHERE a.user_id = u.id)::bigint AS grants
FROM users u
ORDER BY
    CASE u.role WHEN 'superadmin' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END,
    u.id
LIMIT @row_limit::int OFFSET @row_offset::int;

-- name: SetUserRole :one
UPDATE users SET role = @role::user_role
WHERE id = @id::bigint
RETURNING id, phone, name, role, created_at;

-- name: GrantSourceAccess :exec
INSERT INTO admin_source_access (user_id, source_id, level, granted_by)
VALUES (@user_id::bigint, @source_id::smallint, @level::access_level, @granted_by::bigint)
ON CONFLICT (user_id, source_id) DO UPDATE
SET level = EXCLUDED.level, granted_by = EXCLUDED.granted_by, granted_at = now();

-- name: RevokeSourceAccess :execrows
DELETE FROM admin_source_access
WHERE user_id = @user_id::bigint AND source_id = @source_id::smallint;

-- name: ListGrants :many
SELECT a.user_id, a.source_id, a.level, a.granted_at, s.code, s.name
FROM admin_source_access a
JOIN sources s ON s.id = a.source_id
WHERE a.user_id = @user_id::bigint
ORDER BY s.id;

-- name: ListConceptsForSource :many
SELECT c.name, c.description,
       (SELECT count(*) FROM concept_rules r
         WHERE r.concept = c.name
           AND (r.source IS NULL OR r.source = @source_id::smallint))::bigint AS rules
FROM concepts c
ORDER BY c.name;

-- name: AddConcept :exec
INSERT INTO concepts (name, description)
VALUES (@name::text, @description::text)
ON CONFLICT (name) DO UPDATE SET description = EXCLUDED.description;

-- name: AddConceptRule :exec
INSERT INTO concept_rules (concept, source, pattern)
VALUES (@concept::text, @source_id::smallint, @pattern::text)
ON CONFLICT (concept, source, pattern) DO NOTHING;

-- name: AddConceptAlias :exec
-- An alias belongs to whoever claimed it first.
--
-- This used to overwrite on conflict, so every tagging round could quietly
-- take a word off the concept that owned it. That is how the catalogue ended
-- up with three concepts for a rug and the word "ковёр" pointing at whichever
-- had been written last, and how the bare word "масло" came to name the
-- olive-oil concept while "растительное масло" named another.
--
-- Taking an alias away from a concept is an editorial decision, and it belongs
-- to the admin panel, not to a background round of suggestions.
INSERT INTO concept_aliases (alias, concept)
VALUES (@alias::text, @concept::text)
ON CONFLICT (alias) DO NOTHING;

-- name: ConceptsForAliases :many
-- Who already owns these words. Used before storing a proposal, so a concept
-- that is another name for one the shop already has is merged into it rather
-- than added beside it.
SELECT alias, concept
FROM concept_aliases
WHERE alias = ANY (@aliases::text[]);

-- name: CountProductsForAlias :one
-- How much of the catalogue a single word would claim, and across how many
-- groups it is spread.
--
-- A word that names products in several different concepts is not a name for
-- one thing — it is a shelf. "порошок" sits on washing powder and on medicine;
-- accepting it as an alias let a request for mustard powder be answered with
-- laundry detergent.
SELECT
    count(*)::bigint AS products,
    count(DISTINCT t.tag)::bigint AS concepts
FROM products p
LEFT JOIN LATERAL unnest(p.tags) AS t(tag) ON true
WHERE p.source = @source_id::smallint
  AND p.deleted_at IS NULL
  AND p.stock > 0
  AND to_tsvector('russian', p.name) @@ plainto_tsquery('russian', @alias::text);

-- name: SampleProductNames :many
SELECT name
FROM products
WHERE source = @source_id::smallint AND deleted_at IS NULL
ORDER BY id
LIMIT @row_limit::int;

-- name: SampleUntaggedNames :many
-- Names that no rule matched yet. Successive rounds sample from what is still
-- missing, so each one covers new ground instead of re-reading the same
-- prefix of the catalogue.
SELECT name
FROM products
WHERE source = @source_id::smallint
  AND deleted_at IS NULL
  AND cardinality(tags) = 0
ORDER BY id
LIMIT @row_limit::int;

-- name: CountUntagged :one
SELECT count(*)::bigint
FROM products
WHERE source = @source_id::smallint
  AND deleted_at IS NULL
  AND cardinality(tags) = 0;
