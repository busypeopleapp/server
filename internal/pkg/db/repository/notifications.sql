-- ============================================================================
--                                notifications
-- ============================================================================

-- name: InsertNotifications :many
--
-- Notifies users of something; a user already notified under the key is
-- left out, and so are the integrations' bots: they have no inbox.
-- Returns who was notified.
--
INSERT INTO notifications (workspace, "user", kind, data, dedupe_key, actor)
SELECT $1, u, $2, $3, sqlc.narg(dedupe_key)::TEXT, sqlc.narg(actor)::UUID
FROM UNNEST(sqlc.arg(users)::UUID[]) AS u
WHERE NOT EXISTS (SELECT 1 FROM users b WHERE b.id = u AND b.kind = 'bot')
ON CONFLICT ("user", dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING
RETURNING id, "user";

-- name: UpsertNotifications :many
--
-- Notifies users of something; a user already notified under the key has
-- that notification refreshed instead: its new data and actor, now, unread
-- and not emailed, so it comes back at the top with the latest news. The
-- integrations' bots are left out: they have no inbox. Returns who was
-- notified or refreshed.
--
INSERT INTO notifications (workspace, "user", kind, data, dedupe_key, actor)
SELECT $1, u, $2, $3, sqlc.arg(dedupe_key)::TEXT, sqlc.narg(actor)::UUID
FROM UNNEST(sqlc.arg(users)::UUID[]) AS u
WHERE NOT EXISTS (SELECT 1 FROM users b WHERE b.id = u AND b.kind = 'bot')
ON CONFLICT ("user", dedupe_key) WHERE dedupe_key IS NOT NULL DO UPDATE
SET data = EXCLUDED.data, actor = EXCLUDED.actor, created_at = NOW(), read_at = NULL, emailed_at = NULL
RETURNING id, "user";

-- name: SelectNotifications :many
--
-- A member's notifications in a workspace, newest first; unread ones only
-- when @unread_only.
--
SELECT *, COUNT(1) OVER() AS full_count
FROM notifications
WHERE "user" = sqlc.arg(user_id)::UUID AND workspace = sqlc.arg(workspace)::UUID
  AND (NOT sqlc.arg(unread_only)::BOOLEAN OR read_at IS NULL)
ORDER BY id DESC
LIMIT sqlc.arg(max_rows)::INTEGER OFFSET sqlc.arg(skip_rows)::INTEGER;

-- name: CountUnreadNotifications :one
SELECT COUNT(1) FROM notifications
WHERE "user" = sqlc.arg(user_id)::UUID AND workspace = sqlc.arg(workspace)::UUID AND read_at IS NULL;

-- name: MarkNotificationsRead :execrows
--
-- Marks a member's notifications read: @ids, or all of them when empty.
--
UPDATE notifications SET read_at = NOW()
WHERE "user" = sqlc.arg(user_id)::UUID AND workspace = sqlc.arg(workspace)::UUID AND read_at IS NULL
  AND (cardinality(sqlc.arg(ids)::UUID[]) = 0 OR id = ANY(sqlc.arg(ids)::UUID[]));

-- name: SelectNotificationEmailPrefs :one
SELECT * FROM notifications_email_prefs WHERE workspace = $1 AND "user" = sqlc.arg(user_id)::UUID;

-- name: UpsertNotificationEmailPrefs :one
INSERT INTO notifications_email_prefs (workspace, "user", mode, daily_time, batched_per_day)
VALUES ($1, sqlc.arg(user_id)::UUID, $2, $3, $4)
ON CONFLICT (workspace, "user") DO UPDATE
    SET mode = EXCLUDED.mode, daily_time = EXCLUDED.daily_time, batched_per_day = EXCLUDED.batched_per_day
RETURNING *;

-- name: SelectNotificationEmailItems :many
--
-- The notifications that may be emailed, for every member who may be due
-- an email, the most recent @max_per_user each, with how many there are:
-- unread, not emailed yet, created since @since (and before @cutoff for
-- batched members), of members whose mode is not `off` (`daily` by
-- default). With their preferences, to tell who is due now.
--
SELECT workspace, "user", mode, daily_time, batched_per_day, last_emailed_at, id, kind, data, actor, created_at,
       total
FROM (
    SELECT
        n.workspace,
        n."user",
        COALESCE(p.mode, 'daily')::notification_email_mode AS mode,
        COALESCE(p.daily_time, '08:00')::TIME AS daily_time,
        COALESCE(p.batched_per_day, 4)::SMALLINT AS batched_per_day,
        p.last_emailed_at,
        n.id,
        n.kind,
        n.data,
        n.actor,
        n.created_at,
        ROW_NUMBER() OVER (PARTITION BY n.workspace, n."user" ORDER BY n.id DESC) AS rank,
        COUNT(1) OVER (PARTITION BY n.workspace, n."user") AS total
    FROM notifications n
    LEFT JOIN notifications_email_prefs p ON p.workspace = n.workspace AND p."user" = n."user"
    WHERE n.read_at IS NULL
      AND n.emailed_at IS NULL
      AND n.created_at >= sqlc.arg(since)::TIMESTAMPTZ
      AND COALESCE(p.mode, 'daily') <> 'off'
      AND (COALESCE(p.mode, 'daily') = 'daily' OR n.created_at <= sqlc.arg(cutoff)::TIMESTAMPTZ)
) AS due
WHERE rank <= sqlc.arg(max_per_user)::INTEGER
ORDER BY workspace, "user", id DESC;

-- name: MarkNotificationsEmailed :exec
--
-- Records an email of a member's notifications: those up to @until are
-- emailed, and the member was emailed at @now.
--
WITH emailed AS (
    UPDATE notifications SET emailed_at = sqlc.arg(now)::TIMESTAMPTZ
    WHERE notifications.workspace = sqlc.arg(workspace)::UUID AND notifications."user" = sqlc.arg(user_id)::UUID
      AND read_at IS NULL AND emailed_at IS NULL AND created_at <= sqlc.arg(until)::TIMESTAMPTZ
)
INSERT INTO notifications_email_prefs (workspace, "user", last_emailed_at)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(user_id)::UUID, sqlc.arg(now)::TIMESTAMPTZ)
ON CONFLICT (workspace, "user") DO UPDATE SET last_emailed_at = EXCLUDED.last_emailed_at;
