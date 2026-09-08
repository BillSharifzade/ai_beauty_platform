-- name: GetPromptCache :one
UPDATE prompt_cache
SET hits        = hits + 1,
    last_hit_at = now()
WHERE prompt = lower(btrim(@prompt::text))
RETURNING prompt, source, items, model, hits;

-- name: PutPromptCache :exec
INSERT INTO prompt_cache (prompt, source, items, model)
VALUES (lower(btrim(@prompt::text)), @source::smallint, @items::jsonb, @model::text)
ON CONFLICT (prompt) DO UPDATE
SET source      = EXCLUDED.source,
    items       = EXCLUDED.items,
    model       = EXCLUDED.model,
    last_hit_at = now();

-- name: RecordPromptMiss :exec
INSERT INTO prompt_misses (prompt)
VALUES (lower(btrim(@prompt::text)))
ON CONFLICT (prompt) DO UPDATE
SET hits         = prompt_misses.hits + 1,
    last_seen_at = now();

-- name: TopPromptMisses :many
SELECT prompt, hits, first_seen_at, last_seen_at
FROM prompt_misses
ORDER BY hits DESC, last_seen_at DESC
LIMIT @row_limit;

-- name: TopCachedPrompts :many
SELECT prompt, source, hits, model, created_at, last_hit_at
FROM prompt_cache
ORDER BY hits DESC, last_hit_at DESC
LIMIT @row_limit;
