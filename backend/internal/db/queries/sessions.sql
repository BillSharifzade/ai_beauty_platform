-- name: CreateSession :one
INSERT INTO chat_sessions (user_id, title)
VALUES (@user_id::bigint, @title::text)
RETURNING id, user_id, title, stage, questions_asked, questions_goal, created_at, updated_at;

-- name: ListSessions :many
SELECT
    s.id,
    s.title,
    s.stage,
    s.created_at,
    s.updated_at,
    (SELECT count(*) FROM chat_messages m WHERE m.session_id = s.id) AS message_count,
    EXISTS (
        SELECT 1 FROM carts c WHERE c.session_id = s.id AND c.status = 'confirmed'
    ) AS has_confirmed_cart
FROM chat_sessions s
WHERE s.user_id = @user_id::bigint
ORDER BY s.updated_at DESC
LIMIT @row_limit;

-- name: GetSession :one
SELECT id, user_id, title, stage, questions_asked, questions_goal, created_at, updated_at
FROM chat_sessions
WHERE id = @id::bigint AND user_id = @user_id::bigint;

-- name: TouchSession :exec
UPDATE chat_sessions
SET updated_at = now()
WHERE id = @id::bigint;

-- name: SetSessionTitle :exec
UPDATE chat_sessions
SET title = @title::text
WHERE id = @id::bigint AND title = '';

-- name: SetSessionStage :exec
UPDATE chat_sessions
SET stage = @stage::session_stage
WHERE id = @id::bigint;

-- SetSessionQuestions writes the budget and the task it is counted against in
-- one statement: a counter reset that outlives its task name would hand the
-- next task the previous one's remainder.
-- name: SetSessionQuestions :exec
UPDATE chat_sessions
SET questions_asked = @questions_asked::int,
    questions_goal  = @questions_goal::text
WHERE id = @id::bigint;

-- name: DeleteSession :exec
DELETE FROM chat_sessions
WHERE id = @id::bigint AND user_id = @user_id::bigint;

-- name: AddMessage :one
INSERT INTO chat_messages (session_id, role, content, cart_id, plan)
VALUES (
    @session_id::bigint,
    @role::text,
    @content::text,
    sqlc.narg('cart_id')::bigint,
    sqlc.narg('plan')::jsonb
)
RETURNING id, session_id, role, content, cart_id, plan, created_at;

-- name: ListMessages :many
SELECT id, role, content, cart_id, plan, created_at
FROM chat_messages
WHERE session_id = @session_id::bigint
ORDER BY id;

-- LatestPlanMessage is the only list a buyer is allowed to approve.
--
-- Scrolling up to an older list and pressing its button would assemble a
-- basket from a list that has since been replaced — the buyer would be
-- agreeing to something they had already corrected. The button is hidden on
-- older messages, and this query is what makes hiding it more than a
-- suggestion.
-- name: LatestPlanMessage :one
SELECT id, plan
FROM chat_messages
WHERE session_id = @session_id::bigint AND plan IS NOT NULL
ORDER BY id DESC
LIMIT 1;
