--
-- Event invitations (`calendars_attendees`). See
-- internal/pkg/calendars/README.md
--

-- name: SelectEventAttendees :many
--
-- The attendees of events (rows without occurrence) and their answers to
-- single occurrences.
--
SELECT * FROM calendars_attendees
WHERE workspace = sqlc.arg(workspace)::UUID AND event = ANY(sqlc.arg(events)::UUID[])
ORDER BY event, occurrence NULLS FIRST, created_at, "user";

-- name: InsertEventAttendees :exec
INSERT INTO calendars_attendees (workspace, event, "user")
SELECT sqlc.arg(workspace)::UUID, sqlc.arg(event)::UUID, u
FROM UNNEST(sqlc.arg(users)::UUID[]) AS u
ON CONFLICT (workspace, event, "user") WHERE occurrence IS NULL DO NOTHING;

-- name: DeleteEventAttendeesNotIn :many
--
-- Takes the users not in `users` off an event, with their answers.
-- Returns who was taken off.
--
DELETE FROM calendars_attendees
WHERE workspace = sqlc.arg(workspace)::UUID AND event = sqlc.arg(event)::UUID
  AND NOT ("user" = ANY(sqlc.arg(users)::UUID[]))
RETURNING "user";

-- name: CopyEventAttendees :exec
--
-- Invites the attendees of an event to another (a series cut in two), with
-- their answers to all of it, or anew (`reset`).
--
INSERT INTO calendars_attendees (workspace, event, "user", answer, comment, hidden, answered_at)
SELECT a.workspace, sqlc.arg(to_event)::UUID, a."user",
    CASE WHEN sqlc.arg(reset)::BOOLEAN THEN 'needs_action' ELSE a.answer END,
    CASE WHEN sqlc.arg(reset)::BOOLEAN THEN '' ELSE a.comment END,
    a.hidden,
    CASE WHEN sqlc.arg(reset)::BOOLEAN THEN NULL ELSE a.answered_at END
FROM calendars_attendees a
WHERE a.workspace = sqlc.arg(workspace)::UUID AND a.event = sqlc.arg(from_event)::UUID AND a.occurrence IS NULL
ON CONFLICT (workspace, event, "user") WHERE occurrence IS NULL DO NOTHING;

-- name: ResetEventAnswers :exec
--
-- Asks every attendee of an event again: their answers are cleared, those
-- to single occurrences dropped. Removed invitations stay removed.
--
WITH dropped AS (
    DELETE FROM calendars_attendees d
    WHERE d.workspace = sqlc.arg(workspace)::UUID AND d.event = sqlc.arg(event)::UUID AND d.occurrence IS NOT NULL
)
UPDATE calendars_attendees SET answer = 'needs_action', comment = '', answered_at = NULL
WHERE workspace = sqlc.arg(workspace)::UUID AND event = sqlc.arg(event)::UUID AND occurrence IS NULL AND NOT hidden;

-- name: ResetOccurrenceAnswers :exec
--
-- Asks every attendee again about one occurrence of a series.
--
INSERT INTO calendars_attendees (workspace, event, "user", occurrence)
SELECT a.workspace, a.event, a."user", sqlc.arg(occurrence)::TIMESTAMPTZ
FROM calendars_attendees a
WHERE a.workspace = sqlc.arg(workspace)::UUID AND a.event = sqlc.arg(event)::UUID AND a.occurrence IS NULL
  AND NOT a.hidden
ON CONFLICT (workspace, event, "user", occurrence) WHERE occurrence IS NOT NULL
DO UPDATE SET answer = 'needs_action', comment = '', answered_at = NULL;

-- name: AcceptEventForBots :exec
--
-- Answers yes for bots asked about an event, or about occurrences of it.
-- What they answered themselves stays.
--
UPDATE calendars_attendees SET answer = 'accepted', answered_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND event = sqlc.arg(event)::UUID
  AND "user" = ANY(sqlc.arg(bots)::UUID[]) AND answer = 'needs_action' AND NOT hidden;

-- name: AnswerEvent :one
--
-- An attendee's answer to all of an event; it shows the invitation again.
-- No row when they are not invited.
--
UPDATE calendars_attendees SET
    answer      = sqlc.arg(answer)::calendar_answer,
    comment     = sqlc.arg(comment)::TEXT,
    hidden      = FALSE,
    answered_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND event = sqlc.arg(event)::UUID
  AND "user" = sqlc.arg(user_id)::UUID AND occurrence IS NULL
RETURNING *;

-- name: AnswerOccurrence :one
--
-- An attendee's answer to one occurrence of a series.
--
INSERT INTO calendars_attendees (workspace, event, "user", occurrence, answer, comment, answered_at)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(event)::UUID,
    sqlc.arg(user_id)::UUID,
    sqlc.arg(occurrence)::TIMESTAMPTZ,
    sqlc.arg(answer)::calendar_answer,
    sqlc.arg(comment)::TEXT,
    NOW()
)
ON CONFLICT (workspace, event, "user", occurrence) WHERE occurrence IS NOT NULL
DO UPDATE SET answer = EXCLUDED.answer, comment = EXCLUDED.comment, answered_at = NOW()
RETURNING *;

-- name: RemoveInvitation :execrows
--
-- Takes an invitation out of the attendee's calendar: it declines it.
--
UPDATE calendars_attendees SET answer = 'declined', hidden = TRUE, answered_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND event = sqlc.arg(event)::UUID
  AND "user" = sqlc.arg(user_id)::UUID AND occurrence IS NULL;

-- name: SelectInvitationsInRange :many
--
-- The events and series a user is invited to that may have an occurrence
-- in [from, to), but the cancelled ones, and those they removed unless
-- `with_removed`.
--
SELECT e.* FROM calendars_events e
JOIN calendars_attendees a ON a.workspace = e.workspace AND a.event = e.id AND a.occurrence IS NULL
WHERE e.workspace = sqlc.arg(workspace)::UUID AND a."user" = sqlc.arg(user_id)::UUID
  AND (sqlc.arg(with_removed)::BOOLEAN OR NOT a.hidden)
  AND e.parent IS NULL AND e.status <> 'cancelled'
  AND e.starts_at < sqlc.arg(range_to)::TIMESTAMPTZ
  AND (e.last_ends_at IS NULL OR e.last_ends_at > sqlc.arg(range_from)::TIMESTAMPTZ)
ORDER BY e.starts_at, e.id
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: SelectEventOverridesOf :many
--
-- The occurrences of these series changed on their own.
--
SELECT * FROM calendars_events
WHERE workspace = sqlc.arg(workspace)::UUID AND parent = ANY(sqlc.arg(parents)::UUID[])
ORDER BY starts_at, id;

-- name: IsEventAttendee :one
SELECT EXISTS (
    SELECT 1 FROM calendars_attendees
    WHERE workspace = sqlc.arg(workspace)::UUID AND event = sqlc.arg(event)::UUID
      AND "user" = sqlc.arg(user_id)::UUID AND occurrence IS NULL
);

-- name: CountPendingInvitations :one
--
-- How many events and series a user is invited to and has not answered
-- (needs_action, for the whole event), that may have an occurrence in
-- [from, to): as SelectInvitationsInRange lists them, each counted once.
--
SELECT COUNT(1) FROM calendars_events e
JOIN calendars_attendees a ON a.workspace = e.workspace AND a.event = e.id AND a.occurrence IS NULL
WHERE e.workspace = sqlc.arg(workspace)::UUID AND a."user" = sqlc.arg(user_id)::UUID
  AND NOT a.hidden AND a.answer = 'needs_action'
  AND e.parent IS NULL AND e.status <> 'cancelled'
  AND e.starts_at < sqlc.arg(range_to)::TIMESTAMPTZ
  AND (e.last_ends_at IS NULL OR e.last_ends_at > sqlc.arg(range_from)::TIMESTAMPTZ);
