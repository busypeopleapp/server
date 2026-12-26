--
-- The bots of integrations in calls (`chats_calls_bots`), and who lets them
-- have their audio (`chats_calls_bots_answers`). See
-- internal/pkg/chats/README.md
--

-- name: InsertChatCallBot :one
--
-- Invites a bot to a call. One already there is a unique violation.
--
INSERT INTO chats_calls_bots (workspace, "call", "user", integration, project, invited_by, expires_at)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(call_id)::UUID,
    sqlc.arg(user_id)::UUID,
    sqlc.arg(integration)::UUID,
    sqlc.narg(project)::UUID,
    sqlc.narg(invited_by)::UUID,
    sqlc.arg(expires_at)::TIMESTAMPTZ
)
RETURNING *;

-- name: SelectPresentChatCallsBots :many
--
-- The bots invited to calls or in them now, as they are shown.
--
SELECT sqlc.embed(b), COALESCE(i.manifest ->> 'name', '')::TEXT AS name, i.logo_hash
FROM chats_calls_bots b
JOIN integrations i ON i.id = b.integration
WHERE b.workspace = sqlc.arg(workspace)::UUID AND b."call" = ANY(sqlc.arg(calls)::UUID[]) AND b.left_at IS NULL
ORDER BY b.invited_at, b.id;

-- name: SelectChatCallBots :many
--
-- The bots of a call, those that left included.
--
SELECT * FROM chats_calls_bots
WHERE workspace = sqlc.arg(workspace)::UUID AND "call" = sqlc.arg(call_id)::UUID
ORDER BY invited_at, id;

-- name: SelectChatCallBot :one
SELECT sqlc.embed(b), COALESCE(i.manifest ->> 'name', '')::TEXT AS name, i.logo_hash
FROM chats_calls_bots b
JOIN integrations i ON i.id = b.integration
WHERE b.workspace = sqlc.arg(workspace)::UUID AND b.id = sqlc.arg(id)::UUID;

-- name: SelectPresentCallsOfBot :many
--
-- The calls a bot is invited to or in now.
--
SELECT b.id, b."call" FROM chats_calls_bots b
JOIN chats_calls c ON c.workspace = b.workspace AND c.id = b."call" AND c.ended_at IS NULL
WHERE b.workspace = sqlc.arg(workspace)::UUID AND b."user" = sqlc.arg(user_id)::UUID AND b.left_at IS NULL
ORDER BY b.invited_at, b.id;

-- name: JoinChatCallBot :one
--
-- A bot joins a call, with what it says to the people in it. It counts as
-- connected until the SFU tells otherwise.
--
UPDATE chats_calls_bots SET
    joined_at    = NOW(),
    connected    = TRUE,
    reasons      = sqlc.arg(reasons)::JSONB,
    privacy_urls = sqlc.arg(privacy_urls)::JSONB
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
  AND left_at IS NULL AND joined_at IS NULL
RETURNING *;

-- name: LeaveChatCallBot :execrows
UPDATE chats_calls_bots SET
    left_at     = NOW(),
    left_reason = sqlc.arg(reason)::chat_call_bot_left,
    connected   = FALSE
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID AND left_at IS NULL;

-- name: SetChatCallBotConnected :one
--
-- Saves whether the SFU has a bot, unless it told a later state already.
-- Returns whether that changed.
--
UPDATE chats_calls_bots b SET
    connected = sqlc.arg(connected)::BOOLEAN,
    state_at  = sqlc.arg(state_at)::BIGINT
FROM (
    SELECT o.workspace, o.id, o.connected FROM chats_calls_bots o
    WHERE o.workspace = sqlc.arg(workspace)::UUID AND o.id = sqlc.arg(id)::UUID
    FOR UPDATE
) old
WHERE b.workspace = old.workspace AND b.id = old.id
  AND b.left_at IS NULL AND b.joined_at IS NOT NULL AND b.state_at < sqlc.arg(state_at)::BIGINT
RETURNING (old.connected <> b.connected)::BOOLEAN AS changed;

-- name: SelectOngoingChatCallsBots :many
--
-- Every bot invited to a call or in one, for the sweep.
--
SELECT b.* FROM chats_calls_bots b
JOIN chats_calls c ON c.workspace = b.workspace AND c.id = b."call" AND c.ended_at IS NULL
WHERE b.left_at IS NULL
ORDER BY b.expires_at, b.id
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: SelectLastEventBotPresence :one
--
-- The last presence of a bot in the calls of an event, or of one occurrence
-- of a series.
--
SELECT b.* FROM chats_calls_bots b
JOIN chats_calls c ON c.workspace = b.workspace AND c.id = b."call"
WHERE c.workspace = sqlc.arg(workspace)::UUID AND c.event = sqlc.arg(event)::UUID
  AND c.occurrence IS NOT DISTINCT FROM sqlc.narg(occurrence)::TIMESTAMPTZ
  AND b."user" = sqlc.arg(user_id)::UUID
ORDER BY b.invited_at DESC, b.id DESC
LIMIT 1;

-- name: SelectEventBots :many
--
-- The bots among the attendees of an event.
--
SELECT a."user" FROM calendars_attendees a
JOIN users u ON u.id = a."user" AND u.kind = 'bot'
WHERE a.workspace = sqlc.arg(workspace)::UUID AND a.event = sqlc.arg(event)::UUID AND a.occurrence IS NULL
ORDER BY a.created_at, a."user";

-- name: SelectEventForCall :one
--
-- What a bot in the call of an event is told of it: the event, or the
-- occurrence of a series as it was changed on its own, else at its time.
--
SELECT
    e.id,
    e.created_by,
    COALESCE(o.title, e.title)::TEXT AS title,
    COALESCE(o.description, e.description)::TEXT AS description,
    COALESCE(o.location, e.location)::TEXT AS location,
    COALESCE(o.starts_at, sqlc.narg(occurrence)::TIMESTAMPTZ, e.starts_at)::TIMESTAMPTZ AS starts_at,
    COALESCE(
        o.ends_at, sqlc.narg(occurrence)::TIMESTAMPTZ + (e.ends_at - e.starts_at), e.ends_at
    )::TIMESTAMPTZ AS ends_at
FROM calendars_events e
LEFT JOIN calendars_events o
    ON o.workspace = e.workspace AND o.parent = e.id AND o.recurrence_id = sqlc.narg(occurrence)::TIMESTAMPTZ
WHERE e.workspace = sqlc.arg(workspace)::UUID AND e.id = sqlc.arg(event)::UUID;

-- Answers ----------------------------------------------------------------------

-- name: SelectChatCallBotAnswers :many
--
-- The last answer of each person to bots.
--
SELECT DISTINCT ON (bot, "user", guest) * FROM chats_calls_bots_answers
WHERE workspace = sqlc.arg(workspace)::UUID AND bot = ANY(sqlc.arg(bots)::UUID[])
ORDER BY bot, "user", guest, "number" DESC;

-- name: InsertChatCallBotAnswer :one
INSERT INTO chats_calls_bots_answers (workspace, bot, "user", guest, "number", answer, reason_locale, privacy_locale)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(bot)::UUID,
    sqlc.narg(user_id)::UUID,
    sqlc.narg(guest)::UUID,
    sqlc.arg(number)::BIGINT,
    sqlc.arg(answer)::chat_call_bot_answer,
    sqlc.arg(reason_locale)::TEXT,
    sqlc.arg(privacy_locale)::TEXT
)
RETURNING *;

-- The SFUs ---------------------------------------------------------------------

-- name: SelectBotsOfNodeCalls :many
--
-- The bots of the calls going on on a node, those that left included: of
-- every call, or of `calls`.
--
SELECT b.workspace, b.id, b."call", b."user", b.connected, b.state_at, b.joined_at, b.left_reason
FROM chats_calls_bots b
JOIN chats_calls c ON c.workspace = b.workspace AND c.id = b."call"
WHERE c.node = sqlc.arg(node)::UUID AND c.ended_at IS NULL
  AND (sqlc.narg(calls)::UUID[] IS NULL OR c.id = ANY(sqlc.narg(calls)::UUID[]))
ORDER BY b.invited_at, b.id;

-- name: SelectAnswersOfNodeCalls :many
--
-- The last answer of each person to the bots in calls going on on a node.
--
SELECT DISTINCT ON (a.bot, a."user", a.guest)
    a.bot, a."user", a.guest, a."number", (a.answer = 'accepted')::BOOLEAN AS accepted
FROM chats_calls_bots_answers a
JOIN chats_calls_bots b ON b.workspace = a.workspace AND b.id = a.bot AND b.left_at IS NULL
JOIN chats_calls c ON c.workspace = b.workspace AND c.id = b."call"
WHERE c.node = sqlc.arg(node)::UUID AND c.ended_at IS NULL AND c.id = ANY(sqlc.arg(calls)::UUID[])
ORDER BY a.bot, a."user", a.guest, a."number" DESC;

-- What a bot is told -----------------------------------------------------------

-- name: SelectTaskForCall :one
--
-- What a bot in the call of a task's topic is told of the task, whatever it
-- may read itself.
--
SELECT
    t.id, t.number, t.name, t.assignee, t.due_date, t.completed_at, t.description_document,
    COALESCE(s.name, '')::TEXT AS status,
    p.id AS project, p.name AS project_name
FROM tasks t
JOIN projects p ON p.id = t.project
LEFT JOIN tasks_statuses s ON s.id = t.status
WHERE p.workspace = sqlc.arg(workspace)::UUID AND t.id = sqlc.arg(id)::UUID;

-- name: SelectProjectForCall :one
--
-- The project a bot was invited about, while it sees it as a plain member
-- does.
--
SELECT p.id, p.name FROM projects p
WHERE p.id = sqlc.arg(project)::UUID
  AND p.workspace = sqlc.arg(workspace)::UUID
  AND (NOT p.private OR EXISTS (
      SELECT 1 FROM projects_members pm WHERE pm.project = p.id AND pm."user" = sqlc.arg(bot)::UUID
  ));
