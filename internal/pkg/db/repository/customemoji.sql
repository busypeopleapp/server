--
-- Custom emoji of a workspace (internal/pkg/customemoji). A deleted emoji
-- stays as a tombstone (`deleted_at` set, `file` NULL) so its shortcode is
-- never used again in the workspace. See the create migration.
--

-- name: SelectWorkspaceEmojis :many
--
-- The emoji of a workspace, deleted ones left out, by shortcode.
--
SELECT e.* FROM workspaces_emoji e
WHERE e.workspace = sqlc.arg(workspace)::UUID
  AND e.deleted_at IS NULL
ORDER BY e.shortcode;

-- name: SelectWorkspaceEmojiByShortcode :one
--
-- An emoji of a workspace by shortcode, deleted or not: a deleted one
-- holds its shortcode forever.
--
SELECT e.* FROM workspaces_emoji e
WHERE e.workspace = sqlc.arg(workspace)::UUID
  AND e.shortcode = sqlc.arg(shortcode)::TEXT;

-- name: SelectWorkspaceEmojiForUpdate :one
--
-- An emoji of a workspace by shortcode, not deleted, locked for its
-- deletion.
--
SELECT e.* FROM workspaces_emoji e
WHERE e.workspace = sqlc.arg(workspace)::UUID
  AND e.shortcode = sqlc.arg(shortcode)::TEXT
  AND e.deleted_at IS NULL
FOR UPDATE;

-- name: InsertWorkspaceEmoji :many
--
-- Adds an emoji; no row when its shortcode is taken, by an emoji or a
-- deleted one.
--
INSERT INTO workspaces_emoji (workspace, shortcode, file, created_by)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(shortcode)::TEXT, sqlc.arg(file)::UUID, sqlc.narg(created_by)::UUID)
ON CONFLICT (workspace, shortcode) DO NOTHING
RETURNING *;

-- name: MarkWorkspaceEmojiDeleted :exec
--
-- Turns an emoji into the tombstone of its shortcode: its file goes (the
-- caller deletes it), who deleted it and when stay.
--
UPDATE workspaces_emoji SET
    deleted_at = NOW(),
    deleted_by = sqlc.narg(deleted_by)::UUID,
    file       = NULL
WHERE id = sqlc.arg(id)::UUID AND deleted_at IS NULL;

-- name: ShareLiveWorkspaceEmoji :one
--
-- An emoji of a workspace by shortcode, not deleted, locked against its
-- deletion until the transaction ends: a reaction with it is added in
-- that transaction, and the deletion, which waits, then removes it.
--
SELECT e.id FROM workspaces_emoji e
WHERE e.workspace = sqlc.arg(workspace)::UUID
  AND e.shortcode = sqlc.arg(shortcode)::TEXT
  AND e.deleted_at IS NULL
FOR SHARE;
