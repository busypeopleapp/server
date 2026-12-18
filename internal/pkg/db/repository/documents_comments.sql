-- ============================================================================
--                         documents_threads, documents_comments
-- ============================================================================

-- name: InsertThread :one
INSERT INTO documents_threads (workspace, document, block, quote, created_by)
VALUES ($1, sqlc.arg(document)::UUID, sqlc.narg(block)::UUID, sqlc.narg(quote)::TEXT, sqlc.narg(created_by)::UUID)
RETURNING *;

-- name: SelectThread :one
SELECT * FROM documents_threads WHERE id = $1;

-- name: MoveThreadBlocks :execrows
--
-- Moves a page's threads to the blocks that replaced theirs on a save:
-- @moves maps each new block to the one it replaced.
--
UPDATE documents_threads t SET block = m.key::UUID
FROM jsonb_each_text(sqlc.arg(moves)::JSONB) AS m
WHERE t.document = sqlc.arg(document)::UUID AND t.block = m.value::UUID;

-- name: DetachThreads :execrows
--
-- Makes threads whose text or block an edit replaced threads on the whole
-- page: their block goes, their quote stays as context.
--
UPDATE documents_threads SET block = NULL, detached_at = NOW()
WHERE document = sqlc.arg(document)::UUID AND id = ANY(sqlc.arg(ids)::UUID[]) AND detached_at IS NULL;

-- name: SelectThreads :many
SELECT * FROM documents_threads WHERE document = sqlc.arg(document)::UUID ORDER BY created_at, id;

-- name: SetThreadResolved :one
UPDATE documents_threads SET
    resolved_at = CASE WHEN sqlc.arg(resolved)::BOOLEAN THEN NOW() ELSE NULL END,
    resolved_by = CASE WHEN sqlc.arg(resolved)::BOOLEAN THEN sqlc.narg(actor)::UUID ELSE NULL END
WHERE id = $1
RETURNING *;

-- name: InsertComment :one
INSERT INTO documents_comments (thread, body, author) VALUES ($1, $2, sqlc.narg(author)::UUID) RETURNING *;

-- name: SelectComment :one
SELECT * FROM documents_comments WHERE id = $1;

-- name: SelectThreadComments :many
SELECT * FROM documents_comments WHERE thread = ANY(sqlc.arg(threads)::UUID[]) ORDER BY created_at, id;

-- name: MarkCommentEdited :exec
UPDATE documents_comments SET edited_at = NOW() WHERE id = $1;

-- name: DeleteCommentPreviousVersions :exec
--
-- Drops the versions of a comment's body before its latest: a comment
-- keeps no history.
--
DELETE FROM documents_versions v
WHERE v.document = $1
  AND v.version < (SELECT MAX(l.version) FROM documents_versions l WHERE l.document = $1);

-- name: MarkCommentDeleted :exec
UPDATE documents_comments SET deleted_at = NOW() WHERE id = $1;

-- name: SelectThreadParticipants :many
--
-- Who opened a thread or commented in it.
--
SELECT DISTINCT p.u::UUID AS "user" FROM (
    SELECT t.created_by AS u FROM documents_threads t WHERE t.id = sqlc.arg(thread)::UUID
    UNION SELECT c.author AS u FROM documents_comments c WHERE c.thread = sqlc.arg(thread)::UUID AND c.deleted_at IS NULL
) p WHERE p.u IS NOT NULL;

-- name: SelectCommentTarget :one
--
-- The page or the task a comment body belongs to (one of them is set).
--
SELECT t.document, t.task FROM documents_comments c JOIN documents_threads t ON t.id = c.thread WHERE c.body = $1;

-- name: SelectCommentsBodies :many
--
-- The apps comment bodies were written with: `created_*` the one that
-- wrote the comment, `updated_*` the one of its latest edit (or of its
-- writing when never edited).
--
SELECT id, created_via_app, created_via_app_name, updated_via_app, updated_via_app_name
FROM documents WHERE id = ANY(sqlc.arg(bodies)::UUID[]);

-- ============================================================================
--                         task threads
-- ============================================================================

-- name: InsertTaskThread :one
--
-- Opens a thread on a task; `change_*` is the status change it is opened
-- on, if any.
--
INSERT INTO documents_threads (workspace, task, created_by, change_kind, change_status, change_status_name)
VALUES (
    $1, sqlc.arg(task)::UUID, sqlc.narg(created_by)::UUID, sqlc.narg(change_kind)::TEXT,
    sqlc.narg(change_status)::UUID, sqlc.narg(change_status_name)::TEXT
)
RETURNING *;

-- name: SelectTaskThreads :many
--
-- The threads of a task, oldest first, with the status change activity
-- each was opened on (NULL without one, or once the retention swept it).
--
SELECT sqlc.embed(t), a.id AS change_activity
FROM documents_threads t
LEFT JOIN projects_activities a ON a.thread = t.id AND a.action <> 'comment'
WHERE t.task = sqlc.arg(task)::UUID
ORDER BY t.created_at, t.id;

-- name: SelectThreadChangeActivity :one
--
-- The status change activity a thread was opened on.
--
SELECT id FROM projects_activities WHERE thread = sqlc.arg(thread)::UUID AND action <> 'comment' LIMIT 1;

-- name: SelectActivityForThread :one
--
-- An activity a thread is about to be opened on, locked.
--
SELECT * FROM projects_activities WHERE id = $1 FOR UPDATE;

-- name: SetActivityThread :execrows
--
-- Links an activity to the thread opened on it, unless one already is.
--
UPDATE projects_activities SET thread = sqlc.arg(thread)::UUID WHERE id = $1 AND thread IS NULL;

-- name: CountTaskComments :one
--
-- The comments of a task that are not deleted, replies included.
--
SELECT COUNT(1)::BIGINT FROM documents_comments c
JOIN documents_threads t ON t.id = c.thread
WHERE t.task = sqlc.arg(task)::UUID AND c.deleted_at IS NULL;

-- name: CountThreadLiveComments :one
SELECT COUNT(1)::BIGINT FROM documents_comments WHERE thread = $1 AND deleted_at IS NULL;

-- name: DeleteThread :exec
DELETE FROM documents_threads WHERE id = $1;

-- name: SelectTaskCommentNotified :many
--
-- Who a comment of a task thread notifies, but its author, with why: the
-- task's assignee and creator, and who opened the thread or wrote in it.
-- A member may come several times, for several reasons.
--
SELECT r.u::UUID AS "user", r.reason::TEXT AS reason FROM (
    SELECT t.assignee AS u, 'assignee' AS reason FROM tasks t WHERE t.id = sqlc.arg(task)::UUID
    UNION ALL SELECT t.created_by, 'creator' FROM tasks t WHERE t.id = sqlc.arg(task)::UUID
    UNION ALL SELECT th.created_by, 'participant' FROM documents_threads th WHERE th.id = sqlc.arg(thread)::UUID
    UNION ALL SELECT c.author, 'participant' FROM documents_comments c
        WHERE c.thread = sqlc.arg(thread)::UUID AND c.deleted_at IS NULL
) r WHERE r.u IS NOT NULL;

-- name: SelectTaskCommentAudienceAmong :many
--
-- Among @users, those a task comment may notify: the active members of
-- the workspace who are members of the project or workspace admins.
--
SELECT uw."user" FROM users_workspaces uw
JOIN projects p ON p.workspace = uw.workspace AND p.id = sqlc.arg(project)::UUID
WHERE uw.active IS TRUE AND uw."user" = ANY(sqlc.arg(users)::UUID[])
  AND (uw.is_admin OR EXISTS (SELECT 1 FROM projects_members up WHERE up.project = p.id AND up."user" = uw."user"));

-- ============================================================================
--                         documents_comments_reactions
-- ============================================================================

-- name: InsertCommentReaction :execrows
INSERT INTO documents_comments_reactions (comment, "user", emoji)
VALUES (sqlc.arg(comment)::UUID, sqlc.arg(user_id)::UUID, sqlc.arg(emoji)::TEXT)
ON CONFLICT (comment, "user", emoji) DO NOTHING;

-- name: DeleteCommentReaction :execrows
DELETE FROM documents_comments_reactions
WHERE comment = sqlc.arg(comment)::UUID AND "user" = sqlc.arg(user_id)::UUID AND emoji = sqlc.arg(emoji)::TEXT;

-- name: DeleteWorkspaceCommentEmojiReactions :many
--
-- Removes every reaction of a workspace's comments with an emoji (a
-- deleted custom emoji), and returns them with their comment's thread and
-- page, or task.
--
WITH removed AS (
    DELETE FROM documents_comments_reactions r
    WHERE r.emoji = sqlc.arg(emoji)::TEXT
      AND r.comment IN (
          SELECT c.id FROM documents_comments c
          JOIN documents_threads t ON t.id = c.thread
          WHERE t.workspace = sqlc.arg(workspace)::UUID
      )
    RETURNING r.comment, r."user"
)
SELECT removed.comment, removed."user" AS user_id, c.thread, t.document, t.task, tk.project, tk.parent_task
FROM removed
JOIN documents_comments c ON c.id = removed.comment
JOIN documents_threads t ON t.id = c.thread
LEFT JOIN tasks tk ON tk.id = t.task
ORDER BY removed.comment, removed."user";

-- name: SelectCommentEmojis :one
--
-- The number of distinct emoji on a comment, and whether `emoji` is one.
--
SELECT
    COUNT(DISTINCT emoji) AS emojis,
    COALESCE(BOOL_OR(emoji = sqlc.arg(emoji)::TEXT), FALSE)::BOOLEAN AS present
FROM documents_comments_reactions
WHERE comment = sqlc.arg(comment)::UUID;

-- name: SelectCommentsReactions :many
--
-- The reactions of comments: who reacted with each emoji, emoji in the
-- order they were first used.
--
SELECT comment, emoji, ARRAY_AGG("user" ORDER BY created_at)::UUID[] AS users
FROM documents_comments_reactions
WHERE comment = ANY(sqlc.arg(comments)::UUID[])
GROUP BY comment, emoji
ORDER BY comment, MIN(created_at), emoji;
