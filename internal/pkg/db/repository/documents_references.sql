-- ============================================================================
--                            documents_references
-- ============================================================================

-- name: DeleteDocumentReferences :exec
DELETE FROM documents_references WHERE document = $1;

-- name: InsertDocumentReferences :exec
--
-- Records the targets of one kind a document references.
--
INSERT INTO documents_references (workspace, document, kind, target)
SELECT $1, $2, $3, t FROM UNNEST(sqlc.arg(targets)::UUID[]) AS t
ON CONFLICT DO NOTHING;

-- name: SelectReferencingDocuments :many
--
-- The documents, not trashed, whose latest version references a target,
-- by name.
--
SELECT d.*, COUNT(1) OVER() AS full_count
FROM documents_references r
JOIN documents d ON d.id = r.document
WHERE r.workspace = $1 AND r.kind = $2 AND r.target = $3 AND d.trashed_at IS NULL
ORDER BY LOWER(d.name) ASC, d.id ASC
LIMIT $4 OFFSET $5;

-- name: SelectReferencingWorkspaces :many
--
-- The workspaces where a document references a target.
--
SELECT DISTINCT workspace FROM documents_references WHERE kind = $1 AND target = $2;

-- name: SelectActiveMembersAmong :many
--
-- Among @users, the active members of a workspace.
--
SELECT "user" FROM users_workspaces
WHERE workspace = $1 AND active IS TRUE AND "user" = ANY(sqlc.arg(users)::UUID[]);

-- name: SelectActiveGroupMembers :many
--
-- The members of a group of a workspace who are active members of it.
--
SELECT gm."user" FROM workspaces_groups_members gm
JOIN workspaces_groups g ON g.id = gm."group"
JOIN users_workspaces uw ON uw."user" = gm."user" AND uw.workspace = g.workspace AND uw.active IS TRUE
WHERE g.workspace = $1 AND gm."group" = sqlc.arg(group_id)::UUID;

-- name: SelectPrivateQuoteTargets :many
--
-- Among @chats and @messages, those of a private (end-to-end encrypted)
-- chat: the private chats, and the messages of one. Documents never quote
-- them.
SELECT id FROM chats WHERE visibility = 'private' AND id = ANY(sqlc.arg(chats)::UUID[])
UNION
SELECT m.id FROM chats_messages m JOIN chats c ON c.id = m.chat
WHERE c.visibility = 'private' AND m.id = ANY(sqlc.arg(messages)::UUID[]);

-- name: SelectQuotableMessages :many
--
-- Among @messages, those of @workspace a document may quote (in a chat
-- that is not private, and not deleted), with their chat.
SELECT m.id, m.chat
FROM chats_messages m
JOIN chats c ON c.workspace = m.workspace AND c.id = m.chat
WHERE m.workspace = sqlc.arg(workspace)::UUID
  AND m.id = ANY(sqlc.arg(messages)::UUID[])
  AND m.deleted_at IS NULL
  AND c.visibility <> 'private';
