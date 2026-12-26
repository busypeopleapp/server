-- ============================================================================
--                              documents_live
-- ============================================================================

-- name: SelectLiveWriting :one
SELECT * FROM documents_live WHERE document = $1;

-- name: UpsertLiveWriting :one
--
-- Marks a page as written live by a writer, in a version, until
-- @expires_at. The writing going on in this version keeps its start.
--
INSERT INTO documents_live AS l (document, version, writer, expires_at)
VALUES (
    sqlc.arg(document)::UUID, sqlc.arg(version)::INT, sqlc.arg(writer)::UUID, sqlc.arg(expires_at)::TIMESTAMPTZ
)
ON CONFLICT (document) DO UPDATE SET
    version    = EXCLUDED.version,
    writer     = EXCLUDED.writer,
    started_at = CASE
        WHEN l.version = EXCLUDED.version AND l.writer = EXCLUDED.writer THEN l.started_at ELSE NOW()
    END,
    expires_at = EXCLUDED.expires_at
RETURNING *;

-- name: DeleteLiveWriting :execrows
DELETE FROM documents_live WHERE document = $1;

-- name: SelectExpiredLiveWritings :many
--
-- The pages whose live writing expired at @until, the oldest first.
--
SELECT document FROM documents_live
WHERE expires_at <= sqlc.arg(until)::TIMESTAMPTZ
ORDER BY expires_at, document
LIMIT sqlc.arg('limit')::INT;

-- name: DeleteExpiredLiveWriting :one
--
-- Ends the live writing of a page, unless a save pushed its expiry back
-- after @until.
--
DELETE FROM documents_live
WHERE document = sqlc.arg(document)::UUID AND expires_at <= sqlc.arg(until)::TIMESTAMPTZ
RETURNING *;

-- name: ReplaceDocumentVersion :one
--
-- Gives a version written live its new diff, dated now, and unlinks its
-- blocks: the caller links those it holds from now on.
--
WITH unlinked AS (
    DELETE FROM documents_versions_blocks WHERE document_version = sqlc.arg(id)::UUID
)
UPDATE documents_versions SET diff = sqlc.arg(diff)::JSONB, created_at = NOW()
WHERE id = sqlc.arg(id)::UUID
RETURNING *;

-- name: ReplaceDocumentBlock :exec
--
-- Gives a block only a version written live holds its new content, and
-- forgets the files it referenced.
--
WITH forgotten AS (
    DELETE FROM documents_blocks_files WHERE block = sqlc.arg(id)::UUID
)
UPDATE documents_blocks SET
    block_type   = sqlc.arg(block_type)::document_block_type,
    content      = sqlc.arg(content)::JSONB,
    text_content = sqlc.narg(text_content)::TEXT,
    file         = sqlc.narg(file)::UUID,
    updated_at   = NOW()
WHERE id = sqlc.arg(id)::UUID;

-- name: DeleteVersionApprovals :one
--
-- Drops the decisions on a version whose content changed, those of people
-- from outside the workspace included. Returns how many.
--
WITH members AS (
    DELETE FROM documents_approvals
    WHERE document = sqlc.arg(document)::UUID AND version = sqlc.arg(version)::INT
    RETURNING 1
), guests AS (
    DELETE FROM documents_guests_approvals
    WHERE document = sqlc.arg(document)::UUID AND version = sqlc.arg(version)::INT
    RETURNING 1
)
SELECT ((SELECT COUNT(*) FROM members) + (SELECT COUNT(*) FROM guests))::BIGINT AS dropped;
