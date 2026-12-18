--
-- Topics: chats about a subject (a task), synced from it. See
-- internal/pkg/chats/README.md
--

-- name: InsertTopic :one
--
-- Creates the topic of a subject, or nothing when it exists (no row).
--
INSERT INTO chats (
    workspace, kind, visibility, state, name, created_by, subject_type, subject_id, subject_sync, subject_number
)
VALUES (
    sqlc.arg(workspace)::UUID,
    'topic',
    'closed',
    sqlc.arg(state)::chat_state,
    sqlc.arg(name)::TEXT,
    sqlc.narg(created_by)::UUID,
    sqlc.arg(subject_type)::TEXT,
    sqlc.arg(subject_id)::UUID,
    sqlc.narg(subject_sync)::JSONB,
    sqlc.narg(subject_number)::BIGINT
)
ON CONFLICT (workspace, subject_type, subject_id) WHERE subject_type IS NOT NULL DO NOTHING
RETURNING *;

-- name: SelectTopicForUpdate :one
SELECT * FROM chats
WHERE workspace = sqlc.arg(workspace)::UUID
  AND subject_type = sqlc.arg(subject_type)::TEXT
  AND subject_id = sqlc.arg(subject_id)::UUID
FOR UPDATE;

-- name: UpdateTopicSync :one
UPDATE chats SET
    name         = sqlc.arg(name)::TEXT,
    state        = sqlc.arg(state)::chat_state,
    subject_sync = sqlc.narg(subject_sync)::JSONB,
    updated_at   = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
RETURNING *;

-- name: SelectProjectTopicsOfMember :many
--
-- The topics of a project's tasks a user is a member of.
--
SELECT c.id FROM chats c
JOIN tasks t ON t.id = c.subject_id
JOIN chats_members m ON m.workspace = c.workspace AND m.chat = c.id AND m."user" = sqlc.arg(user_id)::UUID
WHERE c.workspace = sqlc.arg(workspace)::UUID
  AND c.kind = 'topic'
  AND c.subject_type = 'task'
  AND t.project = sqlc.arg(project)::UUID;

-- name: UpdateProjectTopicsRole :many
--
-- Gives a user a role in the topics of a project's tasks they are a
-- member of. Returns the topics whose role changed.
--
UPDATE chats_members m SET role = sqlc.arg(role)::chat_member_role
FROM chats c
JOIN tasks t ON t.id = c.subject_id
WHERE m.workspace = c.workspace
  AND m.chat = c.id
  AND m."user" = sqlc.arg(user_id)::UUID
  AND m.role <> sqlc.arg(role)::chat_member_role
  AND c.workspace = sqlc.arg(workspace)::UUID
  AND c.kind = 'topic'
  AND c.subject_type = 'task'
  AND t.project = sqlc.arg(project)::UUID
RETURNING m.chat;

-- name: ArchiveOrphanTopics :many
--
-- Archives the topics of a workspace whose task no longer exists: deleted,
-- with its parent task or with its project.
--
UPDATE chats c SET state = 'archived', updated_at = NOW()
WHERE c.workspace = sqlc.arg(workspace)::UUID
  AND c.kind = 'topic'
  AND c.subject_type = 'task'
  AND c.state <> 'archived'
  AND NOT EXISTS (SELECT 1 FROM tasks t WHERE t.id = c.subject_id)
RETURNING *;
