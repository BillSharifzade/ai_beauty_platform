-- name: ListSources :many
SELECT id, code, name, category, description, disclaimer, exclude_rx, status, owner_id, created_at, updated_at
FROM sources
ORDER BY id;

-- name: GetSourceByCode :one
SELECT id, code, name, category, description, disclaimer, exclude_rx, status, owner_id, created_at, updated_at
FROM sources
WHERE code = @code::text;

-- name: ListAccessibleSourceIDs :many
SELECT s.id
FROM sources s
WHERE s.owner_id = @user_id::bigint
UNION
SELECT a.source_id
FROM admin_source_access a
WHERE a.user_id = @user_id::bigint;
