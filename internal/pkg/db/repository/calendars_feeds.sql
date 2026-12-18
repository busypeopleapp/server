--
-- Calendar feeds (`calendars_feeds`): secret .ics URLs. See
-- internal/pkg/calendars/README.md
--

-- name: UpsertCalendarFeed :one
--
-- Creates a member's feed of a calendar, or replaces its token.
--
INSERT INTO calendars_feeds (workspace, "user", calendar, token_hash)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(user_id)::UUID, sqlc.arg(calendar)::UUID, sqlc.arg(token_hash)::BYTEA)
ON CONFLICT (workspace, "user", calendar) WHERE calendar IS NOT NULL
DO UPDATE SET token_hash = EXCLUDED.token_hash, created_at = NOW(), last_used_at = NULL
RETURNING *;

-- name: UpsertProjectFeed :one
--
-- Creates a member's feed of a project calendar, or replaces its token.
--
INSERT INTO calendars_feeds (workspace, "user", project, token_hash)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(user_id)::UUID, sqlc.arg(project)::UUID, sqlc.arg(token_hash)::BYTEA)
ON CONFLICT (workspace, "user", project) WHERE project IS NOT NULL
DO UPDATE SET token_hash = EXCLUDED.token_hash, created_at = NOW(), last_used_at = NULL
RETURNING *;

-- name: SelectCalendarFeed :one
SELECT * FROM calendars_feeds
WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
  AND calendar = sqlc.arg(calendar)::UUID;

-- name: SelectProjectFeed :one
SELECT * FROM calendars_feeds
WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
  AND project = sqlc.arg(project)::UUID;

-- name: DeleteCalendarFeed :execrows
DELETE FROM calendars_feeds
WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
  AND calendar = sqlc.arg(calendar)::UUID;

-- name: DeleteProjectFeed :execrows
DELETE FROM calendars_feeds
WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
  AND project = sqlc.arg(project)::UUID;

-- name: SelectFeedByToken :one
SELECT * FROM calendars_feeds WHERE token_hash = sqlc.arg(token_hash)::BYTEA;

-- name: TouchFeed :exec
--
-- Records a fetch of a feed, at most once an hour.
--
UPDATE calendars_feeds SET last_used_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
  AND (last_used_at IS NULL OR last_used_at < NOW() - INTERVAL '1 hour');
