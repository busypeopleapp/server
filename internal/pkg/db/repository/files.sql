-- name: InsertFile :one
--
-- Registers the metadata half of a two-step upload. The row starts
-- 'pending' and carries @declared_bytes — the size the client announced —
-- so the quota sum can account for in-flight uploads before any byte has
-- landed. size_bytes stays 0 until MarkFileReady records the measured
-- length.
--
-- The identifier is supplied by the caller rather than defaulted: the
-- object path embeds it, and deriving that path in Go keeps the storage
-- layout in one testable place instead of splitting it across SQL.
--
-- @chat scopes the file to a chat: readable by its members only, and left
-- out of the workspace listing. @background marks a call background image,
-- left out of the listing too, @profile_picture a member's profile
-- picture, left out as well, and @emoji a custom emoji's image, left out too.
--
INSERT INTO files (id, workspace, storage, uploader, name, mime_type, declared_bytes, "path", chat, background, profile_picture, emoji)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: SelectFileByID :one
SELECT * FROM files WHERE id = $1;

-- name: MarkFileReady :execrows
--
-- Flips a pending row to 'ready' and records what was actually stored.
-- The "status = 'pending'" guard makes this a compare-and-set: a replayed
-- or concurrent upload affects 0 rows, letting the caller roll back
-- instead of double-counting the bytes against the storage.
--
-- @width / @height are the original image's pixel dimensions, NULL for
-- anything that did not decode as an image.
--
UPDATE files SET
    status      = 'ready',
    size_bytes  = $2,
    content_hash = $3,
    width       = sqlc.narg(width)::INTEGER,
    height      = sqlc.narg(height)::INTEGER,
    uploaded_at = NOW()
WHERE id = $1 AND status = 'pending';

-- name: DeleteFile :exec
DELETE FROM files WHERE id = $1;

-- name: SumWorkspaceFileBytes :one
--
-- Bytes a workspace is accountable for: what ready files actually occupy,
-- plus what pending uploads have reserved. Counting the reservation stops
-- a burst of concurrent registrations from collectively overshooting the
-- quota; the abandoned-upload sweep gives those bytes back.
--
SELECT COALESCE(SUM(
    CASE WHEN status = 'ready' THEN size_bytes ELSE declared_bytes END
), 0)::BIGINT
FROM files
WHERE workspace = $1;

-- name: SelectWorkspaceFiles :many
--
-- Chat files, call backgrounds, profile pictures and custom emoji are left
-- out: they have their own readers.
--
-- Optional filters (all nullable — NULL means "no filter"):
--   @name:   partial match on file name (ILIKE %...%)
--   @mime:   prefix match on mime type, so 'image/' selects every image
--   @status: exact match on file status
--
SELECT f.*, COUNT(1) OVER() AS full_count
FROM files f
WHERE f.workspace = $1
  AND f.chat IS NULL
  AND NOT f.background
  AND NOT f.profile_picture
  AND NOT f.emoji
  AND CASE WHEN sqlc.narg('name')::TEXT IS NOT NULL
    THEN f."name" ILIKE ('%' || sqlc.narg('name')::TEXT || '%')
    ELSE TRUE END
  AND CASE WHEN sqlc.narg('mime')::TEXT IS NOT NULL
    THEN f.mime_type LIKE (sqlc.narg('mime')::TEXT || '%')
    ELSE TRUE END
  AND CASE WHEN sqlc.narg('status')::file_status IS NOT NULL
    THEN f.status = sqlc.narg('status')::file_status
    ELSE TRUE END
ORDER BY
  CASE WHEN COALESCE(sqlc.narg('desc')::BOOL, TRUE) = TRUE
    THEN f.created_at END DESC,
  CASE WHEN COALESCE(sqlc.narg('desc')::BOOL, TRUE) = FALSE
    THEN f.created_at END ASC
LIMIT $2 OFFSET $3;

-- name: SelectStalePendingFiles :many
--
-- Abandoned uploads: rows that never reached 'ready' and are older than
-- the sweep's grace period. Returned (rather than deleted outright) so the
-- cleaner can drop any partially written object from its storage first.
--
SELECT * FROM files
WHERE status = 'pending' AND created_at < $1
ORDER BY created_at
LIMIT $2;

-- name: SelectUnattachedBotFiles :many
--
-- Chat files with their content that no message has, uploaded before
-- @uploaded_before by a bot, or by an account since deleted. Those of people
-- are left out: they may be in a message still being written.
--
SELECT f.* FROM files f
LEFT JOIN users u ON u.id = f.uploader
WHERE f.chat IS NOT NULL
  AND f.chat_message IS NULL
  AND f.status = 'ready'
  AND f.uploaded_at < sqlc.arg(uploaded_before)::TIMESTAMPTZ
  AND (u.id IS NULL OR u.kind = 'bot')
ORDER BY f.uploaded_at
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: LockUnattachedChatFile :execrows
--
-- Locks a chat file no message has, so that none takes it until the end of
-- the transaction. No row: a message took it, or it is gone.
--
SELECT 1 FROM files
WHERE id = $1 AND chat IS NOT NULL AND chat_message IS NULL
FOR UPDATE;

-- name: SelectWorkspaceFileIDs :many
--
-- Files of a workspace, whatever their status, for the purge of a deleted
-- workspace: each is deleted through the files package so its bytes leave
-- the storage and the storage counter.
--
SELECT id FROM files
WHERE workspace = $1
ORDER BY id
LIMIT $2;

-- name: InsertFileVariant :one
INSERT INTO files_variants (file, kind, width, height, mime_type, size_bytes, "path")
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: SelectFileVariants :many
SELECT * FROM files_variants WHERE file = $1 ORDER BY kind, width;

-- name: SelectFileVariant :one
SELECT * FROM files_variants WHERE file = $1 AND kind = $2 AND width = $3;

-- name: SumFileVariantBytes :one
SELECT COALESCE(SUM(size_bytes), 0)::BIGINT FROM files_variants WHERE file = $1;

-- name: DeleteFileVariants :exec
DELETE FROM files_variants WHERE file = $1;
