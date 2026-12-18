--
-- Custom call backgrounds. See internal/pkg/chats/README.md.
--

-- name: SelectBackgroundFile :one
--
-- The file a background is made of, to check it.
--
SELECT id, workspace, uploader, status, mime_type, size_bytes, background
FROM files
WHERE id = $1;

-- name: InsertCallBackground :exec
INSERT INTO chats_call_backgrounds (workspace, file, owner, shared)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(file)::UUID, sqlc.arg(owner)::UUID, sqlc.arg(shared)::BOOLEAN);

-- name: SelectCallBackgrounds :many
--
-- The backgrounds a user sees in a workspace: the shared ones and their
-- own, newest first.
--
SELECT b.file, b.owner, b.shared, b.created_at,
       f.name, f.mime_type, f.size_bytes, f.width, f.height
FROM chats_call_backgrounds b
JOIN files f ON f.id = b.file
WHERE b.workspace = sqlc.arg(workspace)::UUID
  AND (b.shared OR b.owner = sqlc.arg(user_id)::UUID)
ORDER BY b.created_at DESC, b.file DESC;

-- name: SelectCallBackground :one
SELECT b.file, b.owner, b.shared, b.created_at,
       f.name, f.mime_type, f.size_bytes, f.width, f.height
FROM chats_call_backgrounds b
JOIN files f ON f.id = b.file
WHERE b.workspace = sqlc.arg(workspace)::UUID AND b.file = sqlc.arg(file)::UUID;

-- name: LockCallBackgroundOwner :exec
--
-- Serializes a user's background changes, so their limits hold.
--
SELECT pg_advisory_xact_lock(hashtextextended('chats_call_backgrounds:' || sqlc.arg(owner)::UUID::TEXT, 0));

-- name: CountCallBackgrounds :one
--
-- A user's backgrounds in a workspace, how many of them are shared, and
-- how many the workspace shares.
--
SELECT
    COUNT(*) FILTER (WHERE owner = sqlc.arg(owner)::UUID)::BIGINT AS owned,
    COUNT(*) FILTER (WHERE owner = sqlc.arg(owner)::UUID AND shared)::BIGINT AS owned_shared,
    COUNT(*) FILTER (WHERE shared)::BIGINT AS shared
FROM chats_call_backgrounds
WHERE workspace = sqlc.arg(workspace)::UUID;

-- name: UpdateCallBackgroundShared :execrows
UPDATE chats_call_backgrounds SET shared = sqlc.arg(shared)::BOOLEAN
WHERE workspace = sqlc.arg(workspace)::UUID AND file = sqlc.arg(file)::UUID;
