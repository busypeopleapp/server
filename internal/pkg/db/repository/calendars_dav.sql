--
-- CalDAV (`calendars_app_passwords`, `calendars_sync_states`). See
-- internal/pkg/calendars/README.md
--

-- name: InsertAppPassword :one
INSERT INTO calendars_app_passwords (workspace, "user", name, token_hash)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(user_id)::UUID, sqlc.arg(name)::TEXT, sqlc.arg(token_hash)::BYTEA)
RETURNING *;

-- name: SelectAppPasswords :many
SELECT * FROM calendars_app_passwords
WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
ORDER BY created_at, id;

-- name: CountAppPasswords :one
SELECT COUNT(1) FROM calendars_app_passwords
WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID;

-- name: DeleteAppPassword :execrows
DELETE FROM calendars_app_passwords
WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID AND id = sqlc.arg(id)::UUID;

-- name: SelectAppPasswordByToken :one
SELECT * FROM calendars_app_passwords WHERE token_hash = sqlc.arg(token_hash)::BYTEA;

-- name: TouchAppPassword :exec
--
-- Records a use of an app password, at most once an hour.
--
UPDATE calendars_app_passwords SET last_used_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
  AND (last_used_at IS NULL OR last_used_at < NOW() - INTERVAL '1 hour');

-- name: UpsertSyncState :exec
--
-- Keeps what a collection holds under its sync token; giving the token
-- again keeps it 30 more days. Older states of the collection go.
--
WITH pruned AS (
    DELETE FROM calendars_sync_states
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
      AND collection = sqlc.arg(collection)::TEXT AND token <> sqlc.arg(token)::TEXT
      AND created_at < NOW() - INTERVAL '30 days'
)
INSERT INTO calendars_sync_states (workspace, "user", collection, token, names, etags)
VALUES (
    sqlc.arg(workspace)::UUID, sqlc.arg(user_id)::UUID, sqlc.arg(collection)::TEXT, sqlc.arg(token)::TEXT,
    sqlc.arg(names)::TEXT[], sqlc.arg(etags)::TEXT[]
)
ON CONFLICT (workspace, "user", collection, token) DO UPDATE SET created_at = NOW();

-- name: SelectSyncState :one
SELECT names, etags FROM calendars_sync_states
WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
  AND collection = sqlc.arg(collection)::TEXT AND token = sqlc.arg(token)::TEXT;
