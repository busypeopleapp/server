--
-- Calls (`chats_calls`, `chats_calls_participants`, `chats_calls_guests`). See
-- internal/pkg/chats/README.md. Their bots are in chats_calls_bots.sql
--

-- name: InsertChatCall :one
--
-- Starts a call. A call already ongoing in the chat is a unique violation.
--
INSERT INTO chats_calls (workspace, chat, kind, started_by, ring)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(chat)::UUID,
    sqlc.arg(kind)::chat_call_kind,
    sqlc.narg(started_by)::UUID,
    sqlc.arg(ring)::BOOLEAN
)
RETURNING *;

-- name: SetChatCallMessage :exec
UPDATE chats_calls SET message = sqlc.arg(message)::UUID
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID;

-- name: SetChatCallNode :exec
--
-- Places a call on an SFU.
--
UPDATE chats_calls SET node = sqlc.arg(node)::UUID
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID;

-- name: SelectChatCallForUpdate :one
SELECT * FROM chats_calls WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID FOR UPDATE;

-- name: SelectChatCall :one
SELECT * FROM chats_calls WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID;

-- name: SelectOngoingChatCall :one
SELECT * FROM chats_calls
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID AND ended_at IS NULL;

-- name: EndChatCall :one
--
-- Ends an ongoing call and makes every participant leave it, bots included.
-- No row when it had ended already.
--
WITH leaving AS (
    UPDATE chats_calls_participants SET left_at = NOW()
    WHERE workspace = sqlc.arg(workspace)::UUID AND "call" = sqlc.arg(id)::UUID AND left_at IS NULL
), guests_leaving AS (
    UPDATE chats_calls_guests SET left_at = NOW()
    WHERE workspace = sqlc.arg(workspace)::UUID AND "call" = sqlc.arg(id)::UUID AND left_at IS NULL
), bots_leaving AS (
    UPDATE chats_calls_bots SET left_at = NOW(), left_reason = 'call_ended', connected = FALSE
    WHERE workspace = sqlc.arg(workspace)::UUID AND "call" = sqlc.arg(id)::UUID AND left_at IS NULL
)
UPDATE chats_calls SET
    ended_at   = NOW(),
    end_reason = sqlc.arg(end_reason)::chat_call_end,
    ended_by   = sqlc.narg(ended_by)::UUID
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID AND ended_at IS NULL
RETURNING *;

-- name: SelectChatCalls :many
--
-- A chat's calls, most recent first.
--
SELECT * FROM chats_calls
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID
ORDER BY started_at DESC, id DESC
LIMIT sqlc.arg(max_rows)::INTEGER OFFSET sqlc.arg(skip_rows)::INTEGER;

-- name: SelectStaleChatCalls :many
--
-- Ongoing calls to end: unanswered after `ring_before` (nobody but who
-- started them ever joined, and nobody is invited by email to them), or
-- started before `max_before`. The call of an event waits for people as
-- long as it must, and ends with its event.
--
SELECT c.workspace, c.id,
    (c.started_at < sqlc.arg(max_before)::TIMESTAMPTZ OR c.chat IS NULL)::BOOLEAN AS expired
FROM chats_calls c
WHERE c.ended_at IS NULL
  AND (
      c.started_at < sqlc.arg(max_before)::TIMESTAMPTZ
      OR c.chat IS NULL AND c.event IS NULL
      OR c.chat IS NOT NULL AND c.started_at < sqlc.arg(ring_before)::TIMESTAMPTZ AND NOT EXISTS (
          SELECT 1 FROM chats_calls_participants p
          WHERE p.workspace = c.workspace AND p."call" = c.id AND p."user" IS DISTINCT FROM c.started_by
      ) AND NOT EXISTS (
          SELECT 1 FROM guests_invitations g
          WHERE g.workspace = c.workspace AND g."call" = c.id AND g.revoked_at IS NULL
      )
  )
ORDER BY c.started_at
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: SelectWorkspaceCallUsage :one
--
-- A workspace's call time since `since` (the month's start), in seconds:
-- each call's duration after `since`, ongoing ones until `now`; and how many
-- calls are going on. Calls started before `started_after` (`since` less
-- the longest call) cannot reach into the month.
--
SELECT
    COALESCE(SUM(EXTRACT(EPOCH FROM (
        COALESCE(c.ended_at, sqlc.arg(now)::TIMESTAMPTZ) - GREATEST(c.started_at, sqlc.arg(since)::TIMESTAMPTZ)
    ))), 0)::BIGINT AS used_s,
    COUNT(*) FILTER (WHERE c.ended_at IS NULL)::BIGINT AS ongoing
FROM chats_calls c
WHERE c.workspace = sqlc.arg(workspace)::UUID
  AND c.started_at >= sqlc.arg(started_after)::TIMESTAMPTZ
  AND (c.ended_at IS NULL OR c.ended_at > sqlc.arg(since)::TIMESTAMPTZ);

-- name: SelectOverQuotaChatCalls :many
--
-- Ongoing calls of the workspaces that used up the monthly call hours of
-- their quota (see SelectWorkspaceCallUsage).
--
WITH usage AS (
    SELECT w.workspace, q.call_hours, (
        SELECT COALESCE(SUM(EXTRACT(EPOCH FROM (
            COALESCE(c.ended_at, sqlc.arg(now)::TIMESTAMPTZ) - GREATEST(c.started_at, sqlc.arg(since)::TIMESTAMPTZ)
        ))), 0)
        FROM chats_calls c
        WHERE c.workspace = w.workspace
          AND c.started_at >= sqlc.arg(started_after)::TIMESTAMPTZ
          AND (c.ended_at IS NULL OR c.ended_at > sqlc.arg(since)::TIMESTAMPTZ)
    ) AS used_s
    FROM (SELECT DISTINCT workspace FROM chats_calls WHERE ended_at IS NULL) w
    JOIN workspaces_plans wp ON wp.workspace = w.workspace
    JOIN plans q ON q.id = wp.plan
    WHERE q.call_hours IS NOT NULL
)
SELECT c.workspace, c.id
FROM chats_calls c
JOIN usage u ON u.workspace = c.workspace
WHERE c.ended_at IS NULL AND u.used_s >= u.call_hours * 3600
ORDER BY c.started_at
LIMIT sqlc.arg(max_rows)::INTEGER;

-- Calls of events ------------------------------------------------------------

-- name: LockEventForCall :one
--
-- Locks an event that has a call, so that one only starts at a time.
-- Returns its calendar.
--
SELECT calendar FROM calendars_events
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(event)::UUID AND call_enabled
FOR UPDATE;

-- name: SelectEventCalendar :one
SELECT calendar FROM calendars_events WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(event)::UUID;

-- name: InsertEventCall :one
INSERT INTO chats_calls (workspace, event, occurrence, kind, started_by)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(event)::UUID,
    sqlc.narg(occurrence)::TIMESTAMPTZ,
    sqlc.arg(kind)::chat_call_kind,
    sqlc.arg(started_by)::UUID
)
RETURNING *;

-- name: SelectOngoingEventCall :one
--
-- The call going on of an event, or of one occurrence of a series.
--
SELECT * FROM chats_calls
WHERE workspace = sqlc.arg(workspace)::UUID AND event = sqlc.arg(event)::UUID
  AND occurrence IS NOT DISTINCT FROM sqlc.narg(occurrence)::TIMESTAMPTZ AND ended_at IS NULL
FOR UPDATE;

-- name: SelectOngoingEventCalls :many
--
-- The calls going on of an event, or of the occurrences of a series.
--
SELECT * FROM chats_calls
WHERE workspace = sqlc.arg(workspace)::UUID AND event = sqlc.arg(event)::UUID AND ended_at IS NULL
ORDER BY started_at, id;

-- name: MoveEventCalls :exec
--
-- Gives the calls of a series from an occurrence on to the series that goes
-- on from there.
--
UPDATE chats_calls SET event = sqlc.arg(to_event)::UUID
WHERE workspace = sqlc.arg(workspace)::UUID AND event = sqlc.arg(from_event)::UUID
  AND occurrence >= sqlc.arg(range_from)::TIMESTAMPTZ;

-- Participants ---------------------------------------------------------------

-- name: JoinChatCall :execrows
--
-- Adds a device of a user to a call, unless it is in it already.
--
INSERT INTO chats_calls_participants (workspace, "call", "user", device)
SELECT sqlc.arg(workspace)::UUID, sqlc.arg(id)::UUID, sqlc.arg(user_id)::UUID, sqlc.arg(device)::TEXT
WHERE NOT EXISTS (
    SELECT 1 FROM chats_calls_participants
    WHERE workspace = sqlc.arg(workspace)::UUID AND "call" = sqlc.arg(id)::UUID
      AND "user" = sqlc.arg(user_id)::UUID AND device = sqlc.arg(device)::TEXT AND left_at IS NULL
);

-- name: LeaveChatCall :execrows
UPDATE chats_calls_participants SET left_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND "call" = sqlc.arg(id)::UUID
  AND "user" = sqlc.arg(user_id)::UUID AND device = sqlc.arg(device)::TEXT AND left_at IS NULL;

-- name: CountChatCallParticipants :one
--
-- The members in a call now: guests do not keep it going.
--
SELECT COUNT(DISTINCT "user") FROM chats_calls_participants
WHERE workspace = sqlc.arg(workspace)::UUID AND "call" = sqlc.arg(id)::UUID AND left_at IS NULL;

-- name: SelectChatCallsParticipants :many
--
-- The devices that took part in calls: the members', and the guests'
-- (`external`, whose `user` is the guest) with their name.
--
SELECT workspace, "call", "user", device, joined_at, left_at, ''::TEXT AS name, FALSE::BOOLEAN AS external
FROM chats_calls_participants
WHERE workspace = sqlc.arg(workspace)::UUID AND "call" = ANY(sqlc.arg(calls)::UUID[])
UNION ALL
SELECT workspace, "call", guest, device, joined_at, left_at, name, TRUE
FROM chats_calls_guests
WHERE workspace = sqlc.arg(workspace)::UUID AND "call" = ANY(sqlc.arg(calls)::UUID[])
ORDER BY joined_at, "user", device;

-- name: JoinChatCallAsGuest :execrows
--
-- Adds a device of a guest to a call, unless it is in it already.
--
INSERT INTO chats_calls_guests (workspace, "call", guest, name, device)
SELECT
    sqlc.arg(workspace)::UUID,
    sqlc.arg(id)::UUID,
    sqlc.arg(guest)::UUID,
    sqlc.arg(name)::TEXT,
    sqlc.arg(device)::TEXT
WHERE NOT EXISTS (
    SELECT 1 FROM chats_calls_guests
    WHERE workspace = sqlc.arg(workspace)::UUID AND "call" = sqlc.arg(id)::UUID
      AND guest = sqlc.arg(guest)::UUID AND device = sqlc.arg(device)::TEXT AND left_at IS NULL
);

-- name: LeaveChatCallAsGuest :execrows
--
-- Makes a device of a guest leave a call; all of theirs without `device`.
--
UPDATE chats_calls_guests SET left_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND "call" = sqlc.arg(id)::UUID
  AND guest = sqlc.arg(guest)::UUID AND left_at IS NULL
  AND (sqlc.narg(device)::TEXT IS NULL OR device = sqlc.narg(device)::TEXT);

-- name: UpdateChatMessagePayload :one
--
-- Updates what a message carries besides its text (a call message's call).
--
UPDATE chats_messages SET payload = sqlc.arg(payload)::JSONB
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
RETURNING *;

-- name: CountOngoingChatCalls :one
--
-- How many calls are going on, for metrics.
--
SELECT COUNT(1) FROM chats_calls WHERE ended_at IS NULL;
