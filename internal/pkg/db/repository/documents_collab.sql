-- ============================================================================
--                              documents_collab
-- ============================================================================

-- name: SelectCollab :one
SELECT * FROM documents_collab WHERE document = $1;

-- name: LockCollab :one
--
-- Creates the co-editing state of a document if needed, and locks it.
--
INSERT INTO documents_collab (document) VALUES ($1)
ON CONFLICT (document) DO UPDATE SET document = EXCLUDED.document
RETURNING *;

-- name: UpdateCollab :exec
UPDATE documents_collab SET
    version          = $2,
    base_version     = $3,
    snapshot_version = $4,
    snapshot_steps   = $5,
    updated_at       = NOW()
WHERE document = $1;

-- name: ResetCollab :one
--
-- Starts co-editing again from a version saved outside it: a step version
-- past every client's, so they all reload. A document's first version
-- creates no state (nobody has older content open); returns no row then.
--
INSERT INTO documents_collab AS c (document, version, base_version, snapshot_version, snapshot_steps)
SELECT sqlc.arg(document)::UUID, 1, 1, sqlc.arg(snapshot_version)::INT, 1
WHERE sqlc.arg(snapshot_version)::INT > 1
   OR EXISTS (SELECT 1 FROM documents_collab e WHERE e.document = sqlc.arg(document)::UUID)
ON CONFLICT (document) DO UPDATE SET
    version          = c.version + 1,
    base_version     = c.version + 1,
    snapshot_version = EXCLUDED.snapshot_version,
    snapshot_steps   = c.version + 1,
    updated_at       = NOW()
RETURNING c.version;

-- name: InsertSteps :exec
--
-- Appends steps, numbered from @first.
--
INSERT INTO documents_steps (document, version, step, client_id, author)
SELECT sqlc.arg(document)::UUID, sqlc.arg(first)::INT + (s.ord - 1)::INT, s.step, sqlc.arg(client_id)::TEXT,
       sqlc.narg(author)::UUID
FROM UNNEST(sqlc.arg(steps)::JSONB[]) WITH ORDINALITY AS s(step, ord);

-- name: SelectSteps :many
SELECT version, step, client_id, author FROM documents_steps
WHERE document = $1 AND version > sqlc.arg(since)::INT
ORDER BY version
LIMIT $2;

-- name: DeleteStepsUpTo :exec
DELETE FROM documents_steps WHERE document = $1 AND version <= sqlc.arg(up_to)::INT;
