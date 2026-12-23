-- name: InsertRealtimeChanges :execrows
--
-- Stores a live change, once per audience (users, or a workspace).
--
INSERT INTO realtime_changes (id, audience, workspace, frame, data, content_hash)
SELECT sqlc.arg(id)::UUID, a, sqlc.narg(workspace)::UUID, sqlc.arg(frame)::TEXT, sqlc.narg(data)::JSONB,
       sqlc.arg(content_hash)::BYTEA
FROM UNNEST(sqlc.arg(audiences)::UUID[]) AS a
ON CONFLICT DO NOTHING;

-- name: DeleteRealtimeMemberChanges :execrows
--
-- Deletes the stored changes of a frame type carrying a member's data in a
-- workspace: they were erased.
--
DELETE FROM realtime_changes
WHERE audience = sqlc.arg(workspace)::UUID
  AND frame = sqlc.arg(frame)::TEXT
  AND data->>'user' = sqlc.arg(member)::UUID::TEXT;

-- name: CompactRealtimeChanges :execrows
--
-- Deletes the changes a later one repeats, for the same audience, looking
-- at what was stored since `since`.
--
DELETE FROM realtime_changes c
USING (
    SELECT DISTINCT ON (audience, content_hash) audience, content_hash, id
    FROM realtime_changes
    WHERE created_at >= sqlc.arg(since)::TIMESTAMPTZ
    ORDER BY audience, content_hash, id DESC
) latest
WHERE c.audience = latest.audience AND c.content_hash = latest.content_hash AND c.id < latest.id;

-- name: DeleteExpiredRealtimeChanges :execrows
--
-- Deletes at most `max` changes stored before `before`.
--
DELETE FROM realtime_changes WHERE (audience, id) IN (
    SELECT audience, id FROM realtime_changes
    WHERE created_at < sqlc.arg(before)::TIMESTAMPTZ
    LIMIT sqlc.arg(max)::INTEGER
);

-- name: SelectRealtimeChangesAfter :many
--
-- The changes with an id after `after`, in order, for these audiences (a
-- user and their workspaces): never one of another workspace, such as one
-- the user was removed from since.
--
SELECT id, workspace, frame, data
FROM realtime_changes
WHERE audience = ANY(sqlc.arg(audiences)::UUID[])
  AND (workspace IS NULL OR workspace = ANY(sqlc.arg(workspaces)::UUID[]))
  AND id > sqlc.arg(after)::UUID
ORDER BY id
LIMIT sqlc.arg(max)::INTEGER;
