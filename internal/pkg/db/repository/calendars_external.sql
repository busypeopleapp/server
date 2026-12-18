--
-- People invited to events by email (`calendars_external_attendees`,
-- `calendars_external_links`). See internal/pkg/calendars/README.md
--

-- name: SelectExternalAttendees :many
SELECT * FROM calendars_external_attendees
WHERE workspace = sqlc.arg(workspace)::UUID AND event = ANY(sqlc.arg(events)::UUID[])
ORDER BY event, created_at, id;

-- name: InsertExternalAttendee :one
INSERT INTO calendars_external_attendees
    (workspace, event, email, title, answer, comment, asked_again, answered_at, can_join_call)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(event)::UUID,
    sqlc.arg(email)::TEXT,
    sqlc.arg(title)::TEXT,
    sqlc.arg(answer)::calendar_answer,
    sqlc.arg(comment)::TEXT,
    sqlc.arg(asked_again)::BOOLEAN,
    sqlc.narg(answered_at)::TIMESTAMPTZ,
    sqlc.narg(can_join_call)::BOOLEAN
)
RETURNING *;

-- name: SetExternalCanJoinCall :exec
--
-- The organizer's choice of whether they may join the call of the event.
--
UPDATE calendars_external_attendees SET can_join_call = sqlc.arg(can_join_call)::BOOLEAN
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID;

-- name: CancelExternalAttendees :exec
--
-- Withdraws invitations (the event is deleted, or they are taken off it):
-- their links then say so.
--
UPDATE calendars_external_attendees SET
    event        = NULL,
    title        = sqlc.arg(title)::TEXT,
    cancelled_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND id = ANY(sqlc.arg(ids)::UUID[]);

-- name: ResetExternalAnswers :exec
--
-- Asks the people invited to an event by email again.
--
UPDATE calendars_external_attendees SET
    asked_again = asked_again OR answer <> 'needs_action',
    answer      = 'needs_action',
    comment     = '',
    answered_at = NULL
WHERE workspace = sqlc.arg(workspace)::UUID AND event = sqlc.arg(event)::UUID;

-- name: InsertExternalLink :exec
INSERT INTO calendars_external_links (token_hash, workspace, attendee)
VALUES (sqlc.arg(token_hash)::BYTEA, sqlc.arg(workspace)::UUID, sqlc.arg(attendee)::UUID);

-- name: SelectExternalAttendeeByLink :one
SELECT a.* FROM calendars_external_attendees a
JOIN calendars_external_links l ON l.workspace = a.workspace AND l.attendee = a.id
WHERE l.token_hash = sqlc.arg(token_hash)::BYTEA;

-- name: AnswerExternalAttendee :one
--
-- Their answer. No row once the invitation is withdrawn.
--
UPDATE calendars_external_attendees SET
    answer      = sqlc.arg(answer)::calendar_answer,
    comment     = sqlc.arg(comment)::TEXT,
    asked_again = FALSE,
    answered_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID AND event IS NOT NULL
RETURNING *;
