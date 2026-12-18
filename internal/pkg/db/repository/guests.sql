--
-- Sending limits of the invitations by email to people outside the
-- workspace (`guests_invitations_sent`). See internal/pkg/guests/README.md
--

-- name: LockGuestInvitations :exec
--
-- Serializes the invitations of a workspace, for its limit.
--
SELECT pg_advisory_xact_lock(hashtextextended('guests:' || sqlc.arg(workspace)::UUID::TEXT, 0));

-- name: CountGuestInvitations :one
--
-- How many people a member, and the whole workspace, invited today (UTC).
--
SELECT
    COALESCE(SUM(sent) FILTER (WHERE "user" = sqlc.arg(user_id)::UUID), 0)::BIGINT AS member,
    COALESCE(SUM(sent), 0)::BIGINT AS workspace
FROM guests_invitations_sent
WHERE workspace = sqlc.arg(workspace)::UUID AND day = (NOW() AT TIME ZONE 'UTC')::DATE;

-- name: AddGuestInvitations :exec
--
-- Adds to what a member invited today, and forgets the workspace's earlier
-- days.
--
WITH old AS (
    DELETE FROM guests_invitations_sent o
    WHERE o.workspace = sqlc.arg(workspace)::UUID AND o.day < (NOW() AT TIME ZONE 'UTC')::DATE
)
INSERT INTO guests_invitations_sent (workspace, day, "user", sent)
VALUES (
    sqlc.arg(workspace)::UUID,
    (NOW() AT TIME ZONE 'UTC')::DATE,
    sqlc.arg(user_id)::UUID,
    sqlc.arg(sent)::INTEGER
)
ON CONFLICT (workspace, day, "user") DO UPDATE SET sent = guests_invitations_sent.sent + EXCLUDED.sent;

-- name: UpsertGuest :exec
--
-- Knows an address in a workspace, before inviting it. A known one is
-- locked, so that the cleaner does not delete it meanwhile.
--
INSERT INTO guests (workspace, email)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(email)::TEXT)
ON CONFLICT (workspace, email) DO UPDATE SET email = EXCLUDED.email;

-- name: UpsertGuestInvitation :one
--
-- Invites a guest to a page, or again: a new link, expiry and inviter.
--
INSERT INTO guests_invitations (workspace, email, name, document, can_approve, token_hash, invited_by, expires_at)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(email)::TEXT,
    COALESCE(
        (SELECT g.name FROM guests g WHERE g.workspace = sqlc.arg(workspace)::UUID AND g.email = sqlc.arg(email)::TEXT),
        ''
    ),
    sqlc.arg(document)::UUID,
    sqlc.arg(can_approve)::BOOLEAN,
    sqlc.arg(token_hash)::BYTEA,
    sqlc.arg(invited_by)::UUID,
    sqlc.arg(expires_at)::TIMESTAMPTZ
)
ON CONFLICT (document, email) DO UPDATE SET
    name        = EXCLUDED.name,
    can_approve = EXCLUDED.can_approve,
    token_hash  = EXCLUDED.token_hash,
    invited_by  = EXCLUDED.invited_by,
    created_at  = NOW(),
    expires_at  = EXCLUDED.expires_at,
    opened_at   = NULL,
    revoked_at  = NULL
RETURNING *;

-- name: UpsertGuestCallInvitation :one
--
-- Invites a guest to a call, or again: a new link.
--
INSERT INTO guests_invitations (workspace, email, name, "call", can_approve, token_hash, invited_by, expires_at)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(email)::TEXT,
    COALESCE(
        (SELECT g.name FROM guests g WHERE g.workspace = sqlc.arg(workspace)::UUID AND g.email = sqlc.arg(email)::TEXT),
        ''
    ),
    sqlc.arg(call_id)::UUID,
    FALSE,
    sqlc.arg(token_hash)::BYTEA,
    sqlc.arg(invited_by)::UUID,
    sqlc.arg(expires_at)::TIMESTAMPTZ
)
ON CONFLICT (workspace, "call", email) DO UPDATE SET
    name       = EXCLUDED.name,
    token_hash = EXCLUDED.token_hash,
    invited_by = EXCLUDED.invited_by,
    created_at = NOW(),
    expires_at = EXCLUDED.expires_at,
    opened_at  = NULL,
    revoked_at = NULL
RETURNING *;

-- name: UpsertGuestEventInvitation :exec
--
-- Invites a guest to the calls of an event, or again: a new link, the
-- former ones stop working.
--
WITH old AS (
    DELETE FROM guests_invitations_links l
    USING guests_invitations i
    WHERE i.workspace = sqlc.arg(workspace)::UUID
      AND i.event = sqlc.arg(event)::UUID
      AND i.email = sqlc.arg(email)::TEXT
      AND l.workspace = i.workspace
      AND l.invitation = i.id
)
INSERT INTO guests_invitations (workspace, email, name, event, can_approve, token_hash, invited_by, expires_at)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(email)::TEXT,
    COALESCE(
        (SELECT g.name FROM guests g WHERE g.workspace = sqlc.arg(workspace)::UUID AND g.email = sqlc.arg(email)::TEXT),
        ''
    ),
    sqlc.arg(event)::UUID,
    FALSE,
    sqlc.arg(token_hash)::BYTEA,
    sqlc.arg(invited_by)::UUID,
    sqlc.arg(expires_at)::TIMESTAMPTZ
)
ON CONFLICT (workspace, event, email) DO UPDATE SET
    name       = EXCLUDED.name,
    token_hash = EXCLUDED.token_hash,
    invited_by = EXCLUDED.invited_by,
    created_at = NOW(),
    expires_at = EXCLUDED.expires_at,
    opened_at  = NULL,
    revoked_at = NULL;

-- name: InsertGuestInvitationLink :exec
--
-- One more link for an invitation, next to those it has.
--
INSERT INTO guests_invitations_links (token_hash, workspace, invitation)
VALUES (sqlc.arg(token_hash)::BYTEA, sqlc.arg(workspace)::UUID, sqlc.arg(invitation)::UUID);

-- name: SelectEventGuestInvitations :many
--
-- The invitations to the calls of an event not revoked.
--
SELECT * FROM guests_invitations
WHERE workspace = sqlc.arg(workspace)::UUID AND event = sqlc.arg(event)::UUID AND revoked_at IS NULL
ORDER BY created_at, id;

-- name: ExpireEventGuestInvitations :exec
--
-- Follows the end of an event with the invitations to its calls.
--
UPDATE guests_invitations SET expires_at = sqlc.arg(expires_at)::TIMESTAMPTZ
WHERE workspace = sqlc.arg(workspace)::UUID
  AND event = sqlc.arg(event)::UUID
  AND revoked_at IS NULL
  AND expires_at <> sqlc.arg(expires_at)::TIMESTAMPTZ;

-- name: DenyEventGuest :exec
--
-- Before an invitation to the calls of an event is revoked by a workspace
-- admin: keeps the event from inviting them again. They may not join its
-- call any more, and the others who could, as nobody had chosen who does,
-- still may.
--
UPDATE calendars_external_attendees a SET can_join_call = (a.email <> i.email)
FROM guests_invitations i
WHERE i.workspace = sqlc.arg(workspace)::UUID
  AND i.id = sqlc.arg(id)::UUID
  AND i.event IS NOT NULL
  AND i.revoked_at IS NULL
  AND a.workspace = i.workspace
  AND a.event = i.event
  AND (
      a.email = i.email
      OR a.can_join_call IS NULL AND EXISTS (
          SELECT 1 FROM guests_invitations o
          WHERE o.workspace = i.workspace AND o.event = i.event AND o.email = a.email AND o.revoked_at IS NULL
      )
  );

-- name: CloseEventGuestInvitations :exec
--
-- Revokes the invitations to the calls of events that went with their
-- calendar, which nobody told.
--
UPDATE guests_invitations i SET revoked_at = NOW()
WHERE i.event IS NOT NULL
  AND i.revoked_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM calendars_events e WHERE e.workspace = i.workspace AND e.id = i.event);

-- name: SelectCallGuestInvitations :many
SELECT * FROM guests_invitations
WHERE workspace = sqlc.arg(workspace)::UUID AND "call" = sqlc.arg(call_id)::UUID
ORDER BY created_at DESC, id DESC;

-- name: SelectDocumentGuestInvitations :many
SELECT * FROM guests_invitations
WHERE workspace = sqlc.arg(workspace)::UUID AND document = sqlc.arg(document)::UUID
ORDER BY created_at DESC, id DESC;

-- name: SelectGuestInvitations :many
--
-- The invitations of a workspace, the last first, with the page's name, or
-- the chat of the call and when it ended, which ends the invitation, or the
-- title of the event, empty when not every member may read it; `state`
-- empty for all of them.
--
SELECT
    sqlc.embed(g),
    COALESCE(d.name, '')::TEXT AS document_name,
    c.chat,
    COALESCE(ch.name, '')::TEXT AS chat_name,
    c.ended_at AS call_ended_at,
    (CASE
        WHEN e.private OR k.kind = 'personal' AND k.visibility = 'private' THEN ''
        ELSE COALESCE(e.title, '')
    END)::TEXT AS event_title,
    COUNT(*) OVER ()::BIGINT AS total
FROM guests_invitations g
LEFT JOIN documents d ON d.id = g.document
LEFT JOIN chats_calls c ON c.workspace = g.workspace AND c.id = g."call"
LEFT JOIN chats ch ON ch.workspace = c.workspace AND ch.id = c.chat
LEFT JOIN calendars_events e ON e.workspace = g.workspace AND e.id = g.event
LEFT JOIN calendars k ON k.workspace = e.workspace AND k.id = e.calendar
WHERE g.workspace = sqlc.arg(workspace)::UUID
  AND CASE sqlc.arg(state)::TEXT
      WHEN 'revoked' THEN g.revoked_at IS NOT NULL
      WHEN 'expired' THEN g.revoked_at IS NULL AND LEAST(g.expires_at, c.ended_at) <= NOW()
      WHEN 'accepted'
          THEN g.revoked_at IS NULL AND LEAST(g.expires_at, c.ended_at) > NOW() AND g.opened_at IS NOT NULL
      WHEN 'pending' THEN g.revoked_at IS NULL AND LEAST(g.expires_at, c.ended_at) > NOW() AND g.opened_at IS NULL
      ELSE TRUE
  END
ORDER BY g.created_at DESC, g.id DESC
LIMIT sqlc.arg(max_rows)::INT OFFSET sqlc.arg(skip)::INT;

-- name: RevokeGuestInvitations :many
--
-- Revokes invitations of a workspace, those not revoked yet; of one page
-- or call only when `document` or `call_id` is given. Returns the guests,
-- with the call, or the event, they were invited to.
--
UPDATE guests_invitations i SET revoked_at = NOW()
FROM guests g
WHERE i.workspace = sqlc.arg(workspace)::UUID
  AND i.id = ANY(sqlc.arg(ids)::UUID[])
  AND (sqlc.narg(document)::UUID IS NULL OR i.document = sqlc.narg(document)::UUID)
  AND (sqlc.narg(call_id)::UUID IS NULL OR i."call" = sqlc.narg(call_id)::UUID)
  AND i.revoked_at IS NULL
  AND g.workspace = i.workspace AND g.email = i.email
RETURNING g.id AS guest, i."call", i.event;

-- name: CountGuestInvitation :one
--
-- 1 when a workspace has this invitation, for this page or call when
-- `document` or `call_id` is given.
--
SELECT COUNT(*)::BIGINT FROM guests_invitations
WHERE workspace = sqlc.arg(workspace)::UUID
  AND id = sqlc.arg(id)::UUID
  AND (sqlc.narg(document)::UUID IS NULL OR document = sqlc.narg(document)::UUID)
  AND (sqlc.narg(call_id)::UUID IS NULL OR "call" = sqlc.narg(call_id)::UUID);

-- name: RevokeGuestInvitationsOf :exec
--
-- Revokes what a member leaving the workspace invited people to.
--
UPDATE guests_invitations SET revoked_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND invited_by = sqlc.arg(user_id)::UUID AND revoked_at IS NULL;

-- name: DeleteGuestInvitationsBefore :execrows
--
-- Deletes the invitations over (expired or revoked) before a date.
--
DELETE FROM guests_invitations WHERE LEAST(expires_at, revoked_at) < sqlc.arg(before)::TIMESTAMPTZ;

-- name: DeleteOldGuestInvitationsSent :exec
DELETE FROM guests_invitations_sent WHERE day < (NOW() AT TIME ZONE 'UTC')::DATE;

-- name: CountGuestMails :many
--
-- Counts one more mail today (UTC) to each address, and returns those that
-- had fewer than the limit: the others are not to be mailed.
--
INSERT INTO guests_mails_sent AS m (workspace, day, email)
SELECT sqlc.arg(workspace)::UUID, (NOW() AT TIME ZONE 'UTC')::DATE, e.email
FROM UNNEST(sqlc.arg(emails)::TEXT[]) AS e (email)
GROUP BY e.email
ORDER BY e.email
ON CONFLICT (workspace, day, email) DO UPDATE SET sent = m.sent + 1
WHERE m.sent < sqlc.arg(max_sent)::INTEGER
RETURNING email;

-- name: DeleteOldGuestMailsSent :exec
DELETE FROM guests_mails_sent WHERE day < (NOW() AT TIME ZONE 'UTC')::DATE;

-- name: CloseExternalAttendees :exec
--
-- Dates the cancellation of the invitations whose event went with its
-- calendar or workspace content, which nobody told.
--
UPDATE calendars_external_attendees SET cancelled_at = NOW() WHERE event IS NULL AND cancelled_at IS NULL;

-- name: DeleteExternalAttendeesBefore :execrows
--
-- Deletes the people invited by email to events over before a date
-- (cancelled for them, or whose last occurrence ended), with their links
-- and the notifications naming them.
--
WITH gone AS (
    DELETE FROM calendars_external_attendees a
    WHERE a.cancelled_at < sqlc.arg(before)::TIMESTAMPTZ
       OR EXISTS (
           SELECT 1 FROM calendars_events e
           WHERE e.workspace = a.workspace AND e.id = a.event
             AND (CASE WHEN e.rrule IS NULL THEN e.ends_at ELSE e.last_ends_at END) < sqlc.arg(before)::TIMESTAMPTZ
             AND NOT EXISTS (
                 SELECT 1 FROM calendars_events o
                 WHERE o.workspace = e.workspace AND o.parent = e.id
                   AND o.ends_at >= sqlc.arg(before)::TIMESTAMPTZ
             )
       )
    RETURNING a.workspace, a.id
), told AS (
    DELETE FROM notifications n USING gone g
    WHERE n.workspace = g.workspace AND n.kind IN ('calendar.answer', 'calendar.guest_waiting')
      AND n.data->'external'->>'id' = g.id::TEXT
)
SELECT id FROM gone;

-- name: DeleteGuestsWithoutInvitation :execrows
--
-- Deletes the guests no invitation names any more, with their sessions.
--
DELETE FROM guests g
WHERE NOT EXISTS (SELECT 1 FROM guests_invitations i WHERE i.workspace = g.workspace AND i.email = g.email);

-- name: DeleteExpiredGuestSessions :exec
DELETE FROM guests_sessions WHERE expires_at <= NOW();

-- name: SelectGuestLink :one
--
-- The invitation of a link, who it is for, whether its page is in the
-- trash, and when its call ended.
--
WITH link AS (
    SELECT workspace, id AS invitation FROM guests_invitations WHERE token_hash = sqlc.arg(token_hash)::BYTEA
    UNION ALL
    SELECT workspace, invitation FROM guests_invitations_links WHERE token_hash = sqlc.arg(token_hash)::BYTEA
)
SELECT sqlc.embed(i), sqlc.embed(g), (d.trashed_at IS NOT NULL)::BOOLEAN AS trashed, c.ended_at AS call_ended_at
FROM link l
JOIN guests_invitations i ON i.workspace = l.workspace AND i.id = l.invitation
JOIN guests g ON g.workspace = i.workspace AND g.email = i.email
LEFT JOIN documents d ON d.id = i.document
LEFT JOIN chats_calls c ON c.workspace = i.workspace AND c.id = i."call";

-- name: SelectGuestsInCalls :many
--
-- The guests in a call now, or who left it after a date, so that a token
-- of theirs may still work, with the invitation that let them in.
--
SELECT DISTINCT ON (c.workspace, c.id, g.id) sqlc.embed(i), g.id AS guest, c.id AS call_id
FROM chats_calls_guests p
JOIN chats_calls c ON c.workspace = p.workspace AND c.id = p."call"
JOIN guests g ON g.workspace = p.workspace AND g.id = p.guest
JOIN guests_invitations i
    ON i.workspace = g.workspace AND i.email = g.email AND (i."call" = c.id OR i.event = c.event)
WHERE c.ended_at IS NULL AND (p.left_at IS NULL OR p.left_at > sqlc.arg(left_after)::TIMESTAMPTZ);

-- name: RenewGuestCode :execrows
--
-- Replaces the code of a guest; no row when the last one is too recent, or
-- when too many were sent today (UTC).
--
INSERT INTO guests_codes AS c (workspace, guest, code_hash, expires_at, day)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(guest)::UUID,
    sqlc.arg(code_hash)::BYTEA,
    sqlc.arg(expires_at)::TIMESTAMPTZ,
    (NOW() AT TIME ZONE 'UTC')::DATE
)
ON CONFLICT (workspace, guest) DO UPDATE SET
    code_hash  = EXCLUDED.code_hash,
    attempts   = 0,
    sent_at    = NOW(),
    expires_at = EXCLUDED.expires_at,
    day        = EXCLUDED.day,
    sent       = CASE WHEN c.day = EXCLUDED.day THEN c.sent + 1 ELSE 1 END
WHERE c.sent_at <= sqlc.arg(sent_before)::TIMESTAMPTZ
  AND (c.day < EXCLUDED.day OR c.sent < sqlc.arg(max_sent)::INTEGER);

-- name: SelectGuestCode :one
SELECT * FROM guests_codes WHERE workspace = sqlc.arg(workspace)::UUID AND guest = sqlc.arg(guest)::UUID;

-- name: TryGuestCode :one
--
-- Counts a try of the code of a guest, before it is compared; no row when
-- none is left to try.
--
UPDATE guests_codes SET attempts = attempts + 1
WHERE workspace = sqlc.arg(workspace)::UUID
  AND guest = sqlc.arg(guest)::UUID
  AND code_hash IS NOT NULL
  AND expires_at > NOW()
  AND attempts < sqlc.arg(max_attempts)::INTEGER
RETURNING *;

-- name: UseGuestCode :execrows
--
-- Forgets a code given right; no row when it was used or replaced
-- meanwhile.
--
UPDATE guests_codes SET code_hash = NULL
WHERE workspace = sqlc.arg(workspace)::UUID
  AND guest = sqlc.arg(guest)::UUID
  AND code_hash = sqlc.arg(code_hash)::BYTEA;

-- name: InsertGuestSession :exec
INSERT INTO guests_sessions (workspace, guest, token_hash, expires_at, user_agent, ip, country, region)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(guest)::UUID,
    sqlc.arg(token_hash)::BYTEA,
    sqlc.arg(expires_at)::TIMESTAMPTZ,
    sqlc.arg(user_agent)::TEXT,
    sqlc.narg(ip)::INET,
    sqlc.narg(country)::TEXT,
    sqlc.narg(region)::TEXT
);

-- name: SelectGuestSession :one
SELECT * FROM guests_sessions
WHERE token_hash = sqlc.arg(token_hash)::BYTEA
  AND workspace = sqlc.arg(workspace)::UUID
  AND guest = sqlc.arg(guest)::UUID
  AND expires_at > NOW();

-- name: OpenGuestInvitation :exec
--
-- Dates when a guest first came in with an invitation.
--
UPDATE guests_invitations SET opened_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID AND opened_at IS NULL;

-- name: RenameGuest :exec
--
-- Names a guest, on their invitations too.
--
WITH g AS (
    UPDATE guests SET name = sqlc.arg(name)::TEXT
    WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(guest)::UUID
    RETURNING workspace, email
)
UPDATE guests_invitations i SET name = sqlc.arg(name)::TEXT
FROM g
WHERE i.workspace = g.workspace AND i.email = g.email;
