-- name: RecordSearchMiss :exec
INSERT INTO search_misses (source, term)
VALUES (@source, @term)
ON CONFLICT (source, term) DO UPDATE
SET hits         = search_misses.hits + 1,
    last_seen_at = now();

-- name: TopSearchMisses :many
SELECT
    source,
    term,
    hits,
    first_seen_at,
    last_seen_at
FROM search_misses
WHERE source = @source
ORDER BY hits DESC, last_seen_at DESC
LIMIT @row_limit;
