--
-- Key backups of private chats: the wrapped backup key and its encrypted
-- chunks. See internal/pkg/e2ee/README.md
--

-- name: SelectE2EEBackup :one
SELECT * FROM e2ee_backups WHERE "user" = sqlc.arg(user_id)::UUID;

-- name: UpsertE2EEBackup :one
--
-- Sets a user's backup key, wrapped twice. Replacing it is a new version,
-- emptied: the caller drops the chunks of the previous one.
--
INSERT INTO e2ee_backups ("user", recovery_wrap, password_wrap, password_method, password_params)
VALUES (
    sqlc.arg(user_id)::UUID,
    sqlc.arg(recovery_wrap)::BYTEA,
    sqlc.arg(password_wrap)::BYTEA,
    sqlc.arg(password_method)::TEXT,
    sqlc.arg(password_params)::BYTEA
)
ON CONFLICT ("user") DO UPDATE SET
    version         = e2ee_backups.version + 1,
    recovery_wrap   = EXCLUDED.recovery_wrap,
    password_wrap   = EXCLUDED.password_wrap,
    password_method = EXCLUDED.password_method,
    password_params = EXCLUDED.password_params,
    chunks_count    = 0,
    size_bytes      = 0,
    updated_at      = NOW()
RETURNING *;

-- name: DeleteE2EEBackupChunks :exec
DELETE FROM e2ee_backup_chunks WHERE "user" = sqlc.arg(user_id)::UUID;

-- name: UpdateE2EEBackupPassword :one
--
-- Rewraps the backup key of `version` with a new master password; no row
-- when the backup changed.
--
UPDATE e2ee_backups SET
    password_wrap   = sqlc.arg(password_wrap)::BYTEA,
    password_method = sqlc.arg(password_method)::TEXT,
    password_params = sqlc.arg(password_params)::BYTEA,
    updated_at      = NOW()
WHERE "user" = sqlc.arg(user_id)::UUID AND version = sqlc.arg(version)::INTEGER
RETURNING *;

-- name: DeleteE2EEBackup :execrows
DELETE FROM e2ee_backups WHERE "user" = sqlc.arg(user_id)::UUID;

-- name: ReserveE2EEBackupChunk :one
--
-- Counts a new chunk in the backup of `version`, within `max_size` bytes
-- in all; no row when the backup changed or is full. Locks the backup row
-- until the chunk is stored.
--
UPDATE e2ee_backups SET
    chunks_count = chunks_count + 1,
    size_bytes   = size_bytes + sqlc.arg(size)::BIGINT,
    updated_at   = NOW()
WHERE "user" = sqlc.arg(user_id)::UUID AND version = sqlc.arg(version)::INTEGER
  AND size_bytes + sqlc.arg(size)::BIGINT <= sqlc.arg(max_size)::BIGINT
RETURNING *;

-- name: InsertE2EEBackupChunk :one
INSERT INTO e2ee_backup_chunks ("user", workspace, chunk)
VALUES (sqlc.arg(user_id)::UUID, sqlc.narg(workspace)::UUID, sqlc.arg(chunk)::BYTEA)
RETURNING *;

-- name: SelectE2EEBackupWorkspaces :many
--
-- The workspaces a user's backup chunks belong to, among those they are
-- still an active member of.
--
SELECT DISTINCT c.workspace::UUID AS workspace FROM e2ee_backup_chunks c
JOIN users_workspaces uw ON uw.workspace = c.workspace AND uw."user" = c."user" AND uw.active
WHERE c."user" = sqlc.arg(user_id)::UUID;

-- name: SelectE2EEBackupChunks :many
--
-- A user's backup chunks after `after`, oldest first: those without a
-- workspace, and those of `workspaces` (where the user is a member and
-- recovery is allowed).
--
SELECT * FROM e2ee_backup_chunks
WHERE "user" = sqlc.arg(user_id)::UUID
  AND (sqlc.narg(after)::UUID IS NULL OR id > sqlc.narg(after)::UUID)
  AND (workspace IS NULL OR workspace = ANY(sqlc.arg(workspaces)::UUID[]))
ORDER BY id
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: IsE2EEWorkspaceMember :one
SELECT EXISTS (
    SELECT 1 FROM users_workspaces
    WHERE "user" = sqlc.arg(user_id)::UUID AND workspace = sqlc.arg(workspace)::UUID AND active
);

-- name: SelectE2EEUserWorkspaces :many
--
-- The workspaces a user is an active member of.
--
SELECT workspace FROM users_workspaces WHERE "user" = sqlc.arg(user_id)::UUID AND active ORDER BY workspace;
