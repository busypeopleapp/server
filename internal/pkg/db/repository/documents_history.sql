-- ============================================================================
--                    documents_blocks_lineage, documents_approvals
-- ============================================================================

-- name: InsertBlockLineage :exec
--
-- Links changed blocks to the rows they replaced: @moves maps each new
-- block to its previous one.
--
INSERT INTO documents_blocks_lineage (block, previous)
SELECT m.key::UUID, m.value::UUID FROM jsonb_each_text(sqlc.arg(moves)::JSONB) AS m
ON CONFLICT DO NOTHING;

-- name: SelectBlockSuccessors :many
--
-- For the blocks of a page's latest version (@current), the ones among
-- @stale they replaced, within 100 edits: a client still holding an id
-- the server replaced on a save gets the block that replaced it.
--
WITH RECURSIVE chain AS (
    SELECT l.block AS current, l.previous, 1 AS depth FROM documents_blocks_lineage l
    WHERE l.block = ANY(sqlc.arg(current)::UUID[])
    UNION ALL
    SELECT c.current, l.previous, c.depth + 1 FROM chain c
    JOIN documents_blocks_lineage l ON l.block = c.previous
    WHERE c.depth < 100
)
SELECT DISTINCT chain.current::UUID AS current, chain.previous::UUID AS stale FROM chain
WHERE chain.previous = ANY(sqlc.arg(stale)::UUID[]);

-- name: SelectBlockAncestors :many
--
-- The ids @blocks had before, through the saves that replaced them, 100
-- at most each: a client holding an older id still finds the block.
--
WITH RECURSIVE chain AS (
    SELECT l.block AS current, l.previous, 1 AS depth FROM documents_blocks_lineage l
    WHERE l.block = ANY(sqlc.arg(blocks)::UUID[])
    UNION ALL
    SELECT c.current, l.previous, c.depth + 1 FROM chain c
    JOIN documents_blocks_lineage l ON l.block = c.previous
    WHERE c.depth < 100
)
SELECT chain.current::UUID AS current, chain.previous::UUID AS previous FROM chain
ORDER BY chain.current, chain.depth;

-- name: SelectBlockHistory :many
--
-- A block of a document and the rows it replaced, newest first (100 at
-- most), when a version of the document holds it.
--
WITH RECURSIVE chain AS (
    SELECT b.id, 0 AS depth FROM documents_blocks b
    WHERE b.id = sqlc.arg(block)::UUID
      AND EXISTS (
          SELECT 1 FROM documents_versions_blocks vb
          JOIN documents_versions v ON v.id = vb.document_version
          WHERE vb.block_id = b.id AND v.document = sqlc.arg(document)::UUID)
    UNION ALL
    SELECT l.previous, c.depth + 1 FROM chain c
    JOIN documents_blocks_lineage l ON l.block = c.id
    WHERE c.depth < 99
)
SELECT b.id, b.block_type, b.content, b.text_content, b.created_by, b.created_at, b.via_app, b.via_app_name
FROM chain c JOIN documents_blocks b ON b.id = c.id
ORDER BY c.depth;

-- name: UpsertApproval :one
INSERT INTO documents_approvals (document, version, "user", decision, note)
VALUES ($1, $2, $3, $4, sqlc.narg(note)::TEXT)
ON CONFLICT (document, version, "user") DO UPDATE SET
    decision = EXCLUDED.decision, note = EXCLUDED.note, created_at = NOW()
RETURNING *;

-- name: SelectApprovals :many
SELECT * FROM documents_approvals WHERE document = $1 AND version = $2 ORDER BY created_at, "user";

-- name: UpsertGuestApproval :one
--
-- Records the decision on a page version of someone from outside the
-- workspace, replacing theirs.
--
INSERT INTO documents_guests_approvals (document, version, guest, name, email, decision, note)
VALUES (
    sqlc.arg(document)::UUID,
    sqlc.arg(version)::INT,
    sqlc.arg(guest)::UUID,
    sqlc.arg(name)::TEXT,
    sqlc.arg(email)::TEXT,
    sqlc.arg(decision)::document_approval_decision,
    sqlc.narg(note)::TEXT
)
ON CONFLICT (document, version, guest) DO UPDATE SET
    name = EXCLUDED.name, email = EXCLUDED.email, decision = EXCLUDED.decision, note = EXCLUDED.note,
    created_at = NOW()
RETURNING *;

-- name: SelectGuestApprovals :many
--
-- The decisions on a page version of people from outside the workspace; of
-- one of them only when `guest` is given.
--
SELECT * FROM documents_guests_approvals
WHERE document = sqlc.arg(document)::UUID
  AND version = sqlc.arg(version)::INT
  AND (sqlc.narg(guest)::UUID IS NULL OR guest = sqlc.narg(guest)::UUID)
ORDER BY created_at, guest;

-- name: SelectVersionHeavyDocuments :many
--
-- Documents with more than @min_kept versions, the most first, with their
-- latest version and co-editing snapshot.
--
SELECT d.id, d.workspace, MAX(v.version)::INT AS latest, COUNT(1)::BIGINT AS versions, c.snapshot_version
FROM documents d
JOIN documents_versions v ON v.document = d.id
LEFT JOIN documents_collab c ON c.document = d.id
GROUP BY d.id, d.workspace, c.snapshot_version
HAVING COUNT(1) > sqlc.arg(min_kept)::BIGINT
ORDER BY COUNT(1) DESC, d.id
LIMIT $1;

-- name: DeleteVersionsUpTo :execrows
DELETE FROM documents_versions WHERE document = $1 AND version <= sqlc.arg(up_to)::INT;
