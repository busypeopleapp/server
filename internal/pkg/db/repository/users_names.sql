-- name: SelectUsersNames :one
-- Returns the names row for ("user", workspace) when it exists, otherwise
-- falls back to the instance-level row (workspace IS NULL). Specific match
-- ranks before the fallback via ORDER BY.
SELECT * FROM users_names
WHERE "user" = sqlc.arg('user')
  AND (workspace = sqlc.narg(workspace)::UUID OR workspace IS NULL)
ORDER BY workspace IS NULL ASC
LIMIT 1;

-- name: SelectAllUsersNames :many
SELECT * FROM users_names WHERE "user" = $1;

-- name: DeleteUserNames :exec
DELETE FROM users_names
WHERE "user" = sqlc.arg('user')
  AND CASE
    WHEN sqlc.narg(workspace)::UUID IS NOT NULL THEN workspace = sqlc.narg(workspace)
    ELSE workspace IS NULL
  END;

-- name: UpsertUserNames :one
INSERT INTO users_names ("user", workspace, title, first_name, middle_name, last_name, nickname)
VALUES (sqlc.arg('user'), @workspace, sqlc.narg(title), sqlc.narg(first_name), sqlc.narg(middle_name), sqlc.narg(last_name), sqlc.narg(nickname))
ON CONFLICT ON CONSTRAINT users_names_unique DO UPDATE SET
    title = CASE WHEN sqlc.narg('remove_title')::BOOL IS TRUE THEN NULL
      ELSE COALESCE(sqlc.narg(title), users_names.title) END,
    first_name = CASE WHEN sqlc.narg('remove_first_name')::BOOL IS TRUE THEN NULL
      ELSE COALESCE(sqlc.narg(first_name), users_names.first_name) END,
    middle_name = CASE WHEN sqlc.narg('remove_middle_name')::BOOL IS TRUE THEN NULL
      ELSE COALESCE(sqlc.narg(middle_name), users_names.middle_name) END,
    last_name = CASE WHEN sqlc.narg('remove_last_name')::BOOL IS TRUE THEN NULL
      ELSE COALESCE(sqlc.narg(last_name), users_names.last_name) END,
    nickname = CASE WHEN sqlc.narg('remove_nickname')::BOOL IS TRUE THEN NULL
      ELSE COALESCE(sqlc.narg(nickname), users_names.nickname) END
RETURNING *;
