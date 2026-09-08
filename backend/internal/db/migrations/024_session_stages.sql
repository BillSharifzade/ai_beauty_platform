-- +goose Up
-- +goose StatementBegin

-- The chat is a protocol now, not a stream of turns.
--
-- Before this, a message went straight to a basket and the buyer found out
-- what had been chosen for them only by reading the result. Every list is now
-- agreed twice: once as positions ("рис 1 кг, морковь 600 г" — собирать?) and
-- once as a basket of real products. The second agreement is final: the chat
-- closes and nothing in it can be edited again.
--
-- The stage has to be stored rather than derived. Deriving it — "there is a
-- draft cart, so we must be at the basket" — breaks on the first order of
-- events nobody planned for: a buyer who edits their list after a basket
-- exists is back at the questions with the basket still on screen, and no
-- arrangement of the other tables says so.
CREATE TYPE session_stage AS ENUM (
    'clarifying',  -- questions are still being asked
    'proposed',    -- the positions are on screen, waiting for "Да, собирай"
    'cart',        -- the basket is assembled and can be edited
    'locked'       -- confirmed; read-only forever
);

ALTER TABLE chat_sessions
    ADD COLUMN stage session_stage NOT NULL DEFAULT 'clarifying';

-- The question budget, and the task it belongs to.
--
-- Five questions per task, not per session and not per round of edits. Per
-- session is too few: "добавь лекарства" after a finished pilaf is a new
-- request, and arriving at it with the budget already spent means nobody is
-- asked anything about the medicine. Per round is no budget at all — edit,
-- five questions, edit, five more.
--
-- The task is remembered by name because it does not exist as a row yet: a
-- cart_goals record appears only once a basket is assembled, which is after
-- the questions are over.
ALTER TABLE chat_sessions
    ADD COLUMN questions_asked int  NOT NULL DEFAULT 0,
    ADD COLUMN questions_goal  text NOT NULL DEFAULT '';

-- The list of positions, exactly as it was shown.
--
-- The planner is not deterministic: the same conversation planned twice comes
-- back with a slightly different set of positions. Re-planning on approval
-- would mean the buyer pressed "Да, собирай" under one list and was sold
-- another — the one failure this whole system is built to avoid. So the plan
-- is frozen into the message that displayed it, and approval assembles from
-- the stored copy without calling the model again.
--
-- It hangs off the message rather than the session for the same reason
-- chat_messages.cart_id does (migration 016): the message is the unit of
-- history, and the message is what showed the list.
ALTER TABLE chat_messages
    ADD COLUMN plan jsonb;

CREATE INDEX idx_chat_messages_plan
    ON chat_messages (session_id, id DESC)
    WHERE plan IS NOT NULL;

-- Sessions that existed before stages did.
--
-- Read the stage off what actually happened rather than defaulting everyone to
-- 'clarifying': a session with a confirmed basket must come back locked, or
-- every chat made before today keeps the exact permission this migration
-- exists to remove. Nothing lands in 'proposed' — there are no stored plans in
-- the history and no way to invent one.
--
-- Safe on an empty database: it updates no rows rather than failing, which is
-- the lesson of migration 022.
UPDATE chat_sessions s
SET stage = (
    CASE
        WHEN EXISTS (
            SELECT 1 FROM carts c
            WHERE c.session_id = s.id AND c.status = 'confirmed'
        ) THEN 'locked'
        WHEN EXISTS (
            SELECT 1 FROM carts c
            WHERE c.session_id = s.id AND c.status = 'draft'
        ) THEN 'cart'
        ELSE 'clarifying'
    END
)::session_stage;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS idx_chat_messages_plan;
ALTER TABLE chat_messages  DROP COLUMN IF EXISTS plan;
ALTER TABLE chat_sessions  DROP COLUMN IF EXISTS questions_goal;
ALTER TABLE chat_sessions  DROP COLUMN IF EXISTS questions_asked;
ALTER TABLE chat_sessions  DROP COLUMN IF EXISTS stage;
DROP TYPE IF EXISTS session_stage;

-- +goose StatementEnd
