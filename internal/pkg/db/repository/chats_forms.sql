--
-- The forms people fill in from the buttons of bots' messages
-- (`chats_forms`). See internal/pkg/chats/README.md
--

-- name: InsertChatForm :one
INSERT INTO chats_forms (
    workspace, chat, message, key, "user", integration, bot, state, answered, form, deadline
)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(chat)::UUID,
    sqlc.arg(message)::UUID,
    sqlc.arg(key)::TEXT,
    sqlc.arg(user_id)::UUID,
    sqlc.arg(integration)::UUID,
    sqlc.arg(bot)::UUID,
    sqlc.arg(state)::chat_form_state,
    sqlc.arg(answered)::BOOLEAN,
    sqlc.narg(form)::JSONB,
    sqlc.narg(deadline)::TIMESTAMPTZ
)
RETURNING *;

-- name: SelectOngoingChatForm :one
--
-- The form a person is filling in from a button, if any.
--
SELECT * FROM chats_forms
WHERE workspace = sqlc.arg(workspace)::UUID AND message = sqlc.arg(message)::UUID
  AND key = sqlc.arg(key)::TEXT AND "user" = sqlc.arg(user_id)::UUID
  AND state IN ('waiting', 'open');

-- name: SelectChatForm :one
SELECT * FROM chats_forms WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID;

-- name: SelectChatFormForUpdate :one
SELECT * FROM chats_forms WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID FOR UPDATE;

-- name: UpdateChatForm :one
--
-- Saves everything that changes in a form, which is locked.
--
UPDATE chats_forms SET
    state      = sqlc.arg(state)::chat_form_state,
    submission = sqlc.arg(submission)::INTEGER,
    answered   = sqlc.arg(answered)::BOOLEAN,
    form       = sqlc.narg(form)::JSONB,
    filled     = sqlc.narg(filled)::JSONB,
    problems   = sqlc.narg(problems)::JSONB,
    notice     = sqlc.narg(notice)::JSONB,
    failure    = NULL,
    opens      = sqlc.narg(opens)::JSONB,
    deadline   = sqlc.narg(deadline)::TIMESTAMPTZ,
    updated_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
RETURNING *;

-- name: CancelChatFormsOfMessage :many
--
-- Ends the forms opened from a message, which is deleted.
--
UPDATE chats_forms SET
    state = 'canceled', form = NULL, filled = NULL, problems = NULL, notice = NULL, failure = NULL,
    deadline = NULL, updated_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND message = sqlc.arg(message)::UUID
  AND state IN ('waiting', 'open')
RETURNING workspace, id, "user", state, submission;

-- name: CancelChatFormsOfRemovedIntegrations :many
UPDATE chats_forms f SET
    state = 'canceled', form = NULL, filled = NULL, problems = NULL, notice = NULL, failure = NULL,
    deadline = NULL, updated_at = NOW()
FROM integrations i
WHERE i.id = f.integration AND i.removed_at IS NOT NULL AND f.state IN ('waiting', 'open')
RETURNING f.workspace, f.id, f."user", f.state, f.submission;

-- name: TimeOutChatForms :many
--
-- Opens again the forms whose integration did not answer in time; one that
-- never had a step has failed.
--
UPDATE chats_forms SET
    state = CASE WHEN form IS NULL THEN 'failed' ELSE 'open' END::chat_form_state,
    failure = 'timeout', deadline = NULL, updated_at = NOW()
WHERE state = 'waiting' AND deadline <= sqlc.arg(now)::TIMESTAMPTZ
RETURNING workspace, id, "user", state, submission;

-- name: DeleteOldChatForms :many
--
-- Deletes the forms nothing happened to since a time.
--
DELETE FROM chats_forms WHERE updated_at <= sqlc.arg(before)::TIMESTAMPTZ
RETURNING workspace, id, "user", state, submission;
