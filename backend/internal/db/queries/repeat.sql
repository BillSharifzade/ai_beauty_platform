-- name: SetUserCustomerRef :one
-- Binds an account to the till roll's pseudonymous shopper id.
--
-- An empty string is stored as NULL rather than as '': the partial unique
-- index treats NULL as "not matched" and would treat two empty strings as the
-- same shopper.
UPDATE users
SET customer_ref = nullif(@customer_ref::text, '')
WHERE id = @id::bigint
RETURNING id, phone, name, role, customer_ref, created_at;

-- name: GetUserCustomerRef :one
SELECT customer_ref
FROM users
WHERE id = @id::bigint;

-- name: DueRepeatPredictions :many
-- What this shopper is about to run out of, and has not been told about yet.
--
-- Three filters, and each of them is the difference between a helpful sentence
-- and a dishonest one:
--
--   · the product is still sellable — offering to set aside something the shop
--     no longer stocks is a promise it cannot keep;
--   · no nudge has been sent since the last purchase, so a reminder is spent
--     once per cycle rather than every time the app is opened;
--   · due means today is within the grace window before the expected date, not
--     after it — the point is to catch the shopper before the bottle is empty.
--
-- Not filtered by tenant: one chain per deployment, and the products join is
-- the practical scope. The day a second chain connects, this needs the tenant
-- the way every query in analytics does.
SELECT
    rp.product_id,
    rp.last_bought,
    rp.purchases,
    rp.median_interval_days,
    rp.spread_days,
    rp.expected_on,
    rp.confidence,
    p.name,
    p.brand,
    p.price,
    p.stock
FROM repeat_predictions rp
JOIN products p ON p.id = rp.product_id
WHERE rp.customer_ref = @customer_ref::text
  AND rp.expected_on <= CURRENT_DATE + @grace_days::int
  AND rp.confidence >= @min_confidence::real
  AND p.deleted_at IS NULL
  AND p.stock > 0
  AND NOT EXISTS (
      SELECT 1
        FROM repeat_nudges n
       WHERE n.user_id = @user_id::bigint
         AND n.product_id = rp.product_id
         AND n.nudged_on > rp.last_bought
  )
ORDER BY rp.confidence DESC, rp.expected_on
LIMIT @row_limit::int;

-- name: NudgedOn :one
-- At most one unprompted message a day, whatever is due.
SELECT EXISTS (
    SELECT 1 FROM repeat_nudges
    WHERE user_id = @user_id::bigint AND nudged_on = @day::date
);

-- name: RecordRepeatNudge :exec
INSERT INTO repeat_nudges (user_id, product_id, session_id, expected_on)
VALUES (@user_id::bigint, @product_id::bigint, @session_id::bigint, @expected_on::date)
ON CONFLICT (user_id, product_id, nudged_on) DO NOTHING;

-- name: LatestClarifyingSession :one
-- Where an unprompted message may land.
--
-- Only a chat that is still asking questions. A session at 'proposed' or
-- 'cart' is halfway through the agreement protocol — a list is on screen
-- waiting for "Да, собирай" — and dropping an unrelated sentence between the
-- list and its approval would make the buyer agree to one thing while reading
-- about another. 'locked' is closed for good. Anything else gets a new chat.
SELECT id, title, stage
FROM chat_sessions
WHERE user_id = @user_id::bigint AND stage = 'clarifying'
ORDER BY updated_at DESC
LIMIT 1;
