-- ============================================================================
--                            workspaces_exports
-- ============================================================================
--
-- The archives of a member's data in a workspace (GDPR access and
-- portability). See internal/pkg/exports/README.md.
--

-- name: InsertWorkspaceExport :one
INSERT INTO workspaces_exports (workspace, workspace_name, workspace_slug, "user", requested_by)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(workspace_name)::TEXT,
    sqlc.arg(workspace_slug)::TEXT,
    sqlc.arg(user_id)::UUID,
    sqlc.arg(requested_by)::UUID
)
RETURNING *;

-- name: SelectExportCheck :one
--
-- Whether the user has a membership in the workspace (active or not), and
-- how many exports of their data were asked since a moment, failed ones
-- left out.
--
SELECT
    EXISTS (
        SELECT 1 FROM users_workspaces uw
        WHERE uw.workspace = sqlc.arg(workspace)::UUID AND uw."user" = sqlc.arg(user_id)::UUID
    )::BOOLEAN AS known,
    (
        SELECT COUNT(1) FROM workspaces_exports e
        WHERE e.workspace = sqlc.arg(workspace)::UUID
          AND e."user" = sqlc.arg(user_id)::UUID
          AND e.status <> 'failed'
          AND e.requested_at > sqlc.arg(since)::TIMESTAMPTZ
    )::BIGINT AS recent;

-- name: SelectPendingWorkspaceExport :one
--
-- The export of a member's data by a requester still pending.
--
SELECT * FROM workspaces_exports
WHERE workspace = sqlc.arg(workspace)::UUID
  AND "user" = sqlc.arg(user_id)::UUID
  AND requested_by = sqlc.arg(requested_by)::UUID
  AND status = 'pending'
ORDER BY requested_at DESC
LIMIT 1;

-- name: SelectWorkspaceExport :one
SELECT * FROM workspaces_exports WHERE id = $1;

-- name: SelectWorkspaceExportsByRequester :many
--
-- A requester's exports not expired yet, latest first.
--
SELECT * FROM workspaces_exports
WHERE requested_by = sqlc.arg(requested_by)::UUID
  AND (status <> 'ready' OR expires_at > NOW())
ORDER BY requested_at DESC, id DESC
LIMIT sqlc.arg(max_rows)::INT;

-- name: SelectPendingWorkspaceExports :many
--
-- The exports to build, oldest first.
--
SELECT * FROM workspaces_exports WHERE status = 'pending' ORDER BY requested_at, id LIMIT $1;

-- name: ClaimWorkspaceExport :one
--
-- Records where an attempt writes the archive of a pending export, before
-- it does. Returns where the previous attempt wrote, if any: its object is
-- no longer of use. No row when the export is not pending any more.
--
WITH previous AS (
    SELECT id, "storage", "path" FROM workspaces_exports
    WHERE id = sqlc.arg(id)::UUID AND status = 'pending'
    FOR UPDATE
)
UPDATE workspaces_exports e SET
    "storage" = sqlc.arg(storage_id)::UUID,
    "path"    = sqlc.arg(object_path)::TEXT
FROM previous p
WHERE e.id = p.id
RETURNING p."storage", p."path";

-- name: MarkWorkspaceExportReady :one
--
-- Marks a pending export ready, for the attempt that claimed it last: no
-- row for another one.
--
UPDATE workspaces_exports SET
    status     = 'ready',
    "storage"  = sqlc.arg(storage_id)::UUID,
    size_bytes = sqlc.arg(size_bytes)::BIGINT,
    ready_at   = NOW(),
    expires_at = sqlc.arg(expires_at)::TIMESTAMPTZ
WHERE id = sqlc.arg(id)::UUID AND status = 'pending' AND "path" = sqlc.arg(object_path)::TEXT
RETURNING *;

-- name: MarkWorkspaceExportAttemptFailed :one
--
-- Counts a failed build: the export is failed once it reached the
-- attempts allowed, else stays pending for the next run.
--
UPDATE workspaces_exports SET
    attempts = attempts + 1,
    status   = CASE WHEN attempts + 1 >= sqlc.arg(max_attempts)::INT THEN 'failed'::export_status ELSE status END
WHERE id = sqlc.arg(id)::UUID AND status = 'pending'
RETURNING *;

-- name: SelectExpiredWorkspaceExports :many
--
-- The archives past their expiry, and the failed exports older than a
-- moment, to delete.
--
SELECT * FROM workspaces_exports
WHERE (status = 'ready' AND expires_at <= NOW())
   OR (status = 'failed' AND requested_at <= sqlc.arg(failed_before)::TIMESTAMPTZ)
ORDER BY id
LIMIT sqlc.arg(max_rows)::INT;

-- name: DeleteWorkspaceExport :exec
DELETE FROM workspaces_exports WHERE id = $1;

-- name: SelectExportActiveMember :one
--
-- Whether the user is an active member of the workspace: they are then
-- also told of their export in it.
--
SELECT EXISTS (
    SELECT 1 FROM users_workspaces
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID AND active
)::BOOLEAN AS member;

-- ----------------------------------------------------------------------------
--                                The archive
-- ----------------------------------------------------------------------------
--
-- Each query returns the items of one part of the archive as JSON objects.
-- Those that can be long are read in pages: the items after an id, in id
-- order. Other people are left out: no names, ids only where the member's
-- own items reference them.
--

-- name: SelectExportProfile :one
--
-- Their account, membership, names (in the workspace and in the account)
-- and onboarding.
--
SELECT jsonb_build_object(
    'account', jsonb_build_object(
        'id', u.id, 'email', u.email, 'locale', u.locale, 'time_zone', u.time_zone, 'created_at', u.created_at
    ),
    'membership', (
        SELECT jsonb_build_object(
            'active', uw.active, 'admin', uw.is_admin, 'position', uw."position", 'joined_at', uw.added_on,
            'invited_at', uw.invited_at, 'picture', uw.picture, 'picture_color', uw.picture_color
        )
        FROM users_workspaces uw
        WHERE uw.workspace = sqlc.arg(workspace)::UUID AND uw."user" = u.id
    ),
    'names', COALESCE((
        SELECT jsonb_agg(jsonb_build_object(
            'scope', CASE WHEN n.workspace IS NULL THEN 'account' ELSE 'workspace' END,
            'title', n.title, 'first_name', n.first_name, 'middle_name', n.middle_name,
            'last_name', n.last_name, 'nickname', n.nickname
        ) ORDER BY n.workspace NULLS FIRST)
        FROM users_names n
        WHERE n."user" = u.id AND (n.workspace IS NULL OR n.workspace = sqlc.arg(workspace)::UUID)
    ), '[]'::JSONB),
    'onboarding', (
        SELECT jsonb_build_object(
            'skipped', o.skipped, 'dismissed_at', o.dismissed_at, 'completed_at', o.completed_at
        )
        FROM users_onboarding o
        WHERE o.workspace = sqlc.arg(workspace)::UUID AND o."user" = u.id
    )
)::JSONB AS item
FROM users u
WHERE u.id = sqlc.arg(user_id)::UUID;

-- name: SelectExportGroups :many
SELECT jsonb_build_object(
    'id', g.id, 'name', g.name, 'description', g.description, 'added_on', m.added_on
)::JSONB AS item
FROM workspaces_groups_members m
JOIN workspaces_groups g ON g.id = m."group"
WHERE g.workspace = sqlc.arg(workspace)::UUID AND m."user" = sqlc.arg(user_id)::UUID
ORDER BY g.name, g.id;

-- name: SelectExportProjects :many
SELECT jsonb_build_object(
    'id', p.id, 'name', p.name, 'slug', p.slug, 'admin', up.is_admin, 'added_on', up.added_on,
    'archived_at', p.archived_at
)::JSONB AS item
FROM projects_members up
JOIN projects p ON p.id = up.project
WHERE p.workspace = sqlc.arg(workspace)::UUID AND up."user" = sqlc.arg(user_id)::UUID
ORDER BY p.name, p.id;

-- name: SelectExportEmoji :many
--
-- The custom emoji they added: a live one's image is under files/, a
-- deleted one keeps its shortcode only.
--
SELECT jsonb_build_object(
    'shortcode', e.shortcode, 'file', e.file, 'added_at', e.created_at, 'deleted_at', e.deleted_at
)::JSONB AS item
FROM workspaces_emoji e
WHERE e.workspace = sqlc.arg(workspace)::UUID AND e.created_by = sqlc.arg(user_id)::UUID
ORDER BY e.shortcode;

-- name: SelectExportChats :many
--
-- The chats they are in; private ones are end-to-end encrypted.
--
SELECT jsonb_build_object(
    'id', c.id, 'name', c.name, 'kind', c.kind, 'visibility', c.visibility,
    'encrypted', c.visibility = 'private', 'role', cm.role, 'joined_at', cm.joined_at
)::JSONB AS item
FROM chats_members cm
JOIN chats c ON c.workspace = cm.workspace AND c.id = cm.chat
WHERE cm.workspace = sqlc.arg(workspace)::UUID AND cm."user" = sqlc.arg(user_id)::UUID
ORDER BY c.id;

-- name: SelectExportMessages :many
--
-- Their messages (system ones left out), with their attachments. Those of
-- end-to-end encrypted chats are marked so, without their ciphertext.
--
SELECT m.id, jsonb_build_object(
    'id', m.id,
    'chat', jsonb_build_object('id', c.id, 'name', c.name, 'kind', c.kind),
    'kind', m.kind,
    'encrypted', m.ciphertext IS NOT NULL OR m.kind = 'encrypted',
    'text', CASE WHEN m.ciphertext IS NULL AND m.kind <> 'encrypted' THEN m.body END,
    'payload', CASE WHEN m.ciphertext IS NULL AND m.kind <> 'encrypted' THEN m.payload END,
    'thread', m.thread_root,
    'reply_to', m.reply_to,
    'created_at', m.created_at,
    'edited_at', m.edited_at,
    'deleted_at', m.deleted_at,
    'attachments', COALESCE((
        SELECT jsonb_agg(jsonb_build_object('file', f.id, 'name', f.name) ORDER BY mf."position")
        FROM chats_messages_files mf
        JOIN files f ON f.id = mf.file
        WHERE mf.workspace = m.workspace AND mf.message = m.id
    ), '[]'::JSONB)
)::JSONB AS item
FROM chats_messages m
JOIN chats c ON c.workspace = m.workspace AND c.id = m.chat
WHERE m.workspace = sqlc.arg(workspace)::UUID
  AND m.author = sqlc.arg(user_id)::UUID
  AND m.kind <> 'system'
  AND m.id > sqlc.arg(after)::UUID
ORDER BY m.id
LIMIT sqlc.arg(max_rows)::INT;

-- name: SelectExportReactions :many
SELECT jsonb_build_object(
    'message', r.message, 'chat', jsonb_build_object('id', c.id, 'name', c.name, 'kind', c.kind),
    'emoji', r.emoji, 'created_at', r.created_at
)::JSONB AS item
FROM chats_messages_reactions r
JOIN chats_messages m ON m.workspace = r.workspace AND m.id = r.message
JOIN chats c ON c.workspace = m.workspace AND c.id = m.chat
WHERE r.workspace = sqlc.arg(workspace)::UUID AND r."user" = sqlc.arg(user_id)::UUID
ORDER BY r.message, r.emoji;

-- name: SelectExportVotes :many
SELECT jsonb_build_object(
    'message', v.message, 'chat', jsonb_build_object('id', c.id, 'name', c.name, 'kind', c.kind),
    'option', v.option, 'answer', p.options[v.option + 1], 'voted_at', v.voted_at
)::JSONB AS item
FROM chats_polls_votes v
JOIN chats_polls p ON p.workspace = v.workspace AND p.message = v.message
JOIN chats c ON c.workspace = p.workspace AND c.id = p.chat
WHERE v.workspace = sqlc.arg(workspace)::UUID AND v."user" = sqlc.arg(user_id)::UUID
ORDER BY v.message, v.option;

-- name: SelectExportComments :many
--
-- Their comments on pages and tasks, as text: the text of the latest
-- version of their body.
--
SELECT c.id, jsonb_build_object(
    'id', c.id,
    'on', CASE
        WHEN t.task IS NOT NULL THEN jsonb_build_object(
            'kind', 'task', 'id', tk.id, 'number', tk.number, 'name', tk.name, 'project', p.name
        )
        ELSE jsonb_build_object('kind', 'page', 'id', d.id, 'name', d.name)
    END,
    'quote', t.quote,
    'resolved_at', t.resolved_at,
    'created_at', c.created_at,
    'edited_at', c.edited_at,
    'deleted_at', c.deleted_at,
    'text', (
        SELECT STRING_AGG(b.text_content, E'\n' ORDER BY vb.block_order)
        FROM documents_versions v
        JOIN documents_versions_blocks vb ON vb.document_version = v.id
        JOIN documents_blocks b ON b.id = vb.block_id
        WHERE v.document = c.body
          AND v.version = (SELECT MAX(v2.version) FROM documents_versions v2 WHERE v2.document = c.body)
    )
)::JSONB AS item
FROM documents_comments c
JOIN documents_threads t ON t.id = c.thread
LEFT JOIN documents d ON d.id = t.document
LEFT JOIN tasks tk ON tk.id = t.task
LEFT JOIN projects p ON p.id = tk.project
WHERE t.workspace = sqlc.arg(workspace)::UUID
  AND c.author = sqlc.arg(user_id)::UUID
  AND c.id > sqlc.arg(after)::UUID
ORDER BY c.id
LIMIT sqlc.arg(max_rows)::INT;

-- name: SelectExportPages :many
--
-- The pages they own or created.
--
SELECT
    d.id,
    d.name,
    d.created_at,
    d.updated_at,
    d.trashed_at,
    COALESCE(d.created_by = sqlc.arg(user_id)::UUID, FALSE)::BOOLEAN AS created,
    EXISTS (
        SELECT 1 FROM documents_owners o WHERE o.document = d.id AND o."user" = sqlc.arg(user_id)::UUID
    )::BOOLEAN AS owned
FROM documents d
WHERE d.workspace = sqlc.arg(workspace)::UUID
  AND d.profile = 'page'
  AND (
      d.created_by = sqlc.arg(user_id)::UUID
      OR EXISTS (
          SELECT 1 FROM documents_owners o WHERE o.document = d.id AND o."user" = sqlc.arg(user_id)::UUID
      )
  )
  AND d.id > sqlc.arg(after)::UUID
ORDER BY d.id
LIMIT sqlc.arg(max_rows)::INT;

-- name: SelectExportTasks :many
--
-- The tasks they created or are assigned, the description as text.
--
SELECT t.id, jsonb_build_object(
    'id', t.id,
    'number', t.number,
    'name', t.name,
    'project', jsonb_build_object('id', p.id, 'name', p.name),
    'parent', t.parent_task,
    'status', s.name,
    'milestone', ms.name,
    'sprint', t.sprint,
    'due_date', t.due_date,
    'completed_at', t.completed_at,
    'closed', t.closed,
    'archived_at', t.archived_at,
    'created_at', t.created_at,
    'updated_at', t.updated_at,
    'created', COALESCE(t.created_by = sqlc.arg(user_id)::UUID, FALSE),
    'assigned', COALESCE(t.assignee = sqlc.arg(user_id)::UUID, FALSE),
    'labels', COALESCE((
        SELECT jsonb_agg(jsonb_build_object('label', k.name, 'value', lv.value) ORDER BY k.name, lv."position")
        FROM tasks_labels tl
        JOIN labels_keys k ON k.id = tl.category
        JOIN labels_values lv ON lv.id = tl.value
        WHERE tl.task = t.id
    ), '[]'::JSONB),
    'description', (
        SELECT STRING_AGG(b.text_content, E'\n' ORDER BY vb.block_order)
        FROM documents_versions v
        JOIN documents_versions_blocks vb ON vb.document_version = v.id
        JOIN documents_blocks b ON b.id = vb.block_id
        WHERE v.document = t.description_document
          AND v.version = (SELECT MAX(v2.version) FROM documents_versions v2 WHERE v2.document = t.description_document)
    )
)::JSONB AS item
FROM tasks t
JOIN projects p ON p.id = t.project
LEFT JOIN tasks_statuses s ON s.id = t.status
LEFT JOIN projects_milestones ms ON ms.id = t.milestone
WHERE t.workspace = sqlc.arg(workspace)::UUID
  AND (t.created_by = sqlc.arg(user_id)::UUID OR t.assignee = sqlc.arg(user_id)::UUID)
  AND t.id > sqlc.arg(after)::UUID
ORDER BY t.id
LIMIT sqlc.arg(max_rows)::INT;

-- name: SelectExportEvents :many
--
-- The events of their personal calendar, and those they created in shared
-- calendars.
--
SELECT e.id, jsonb_build_object(
    'id', e.id,
    'calendar', jsonb_build_object('id', c.id, 'name', c.name, 'kind', c.kind),
    'created', COALESCE(e.created_by = sqlc.arg(user_id)::UUID, FALSE),
    'title', e.title,
    'description', e.description,
    'location', e.location,
    'meeting', e.meeting,
    'starts_at', e.starts_at,
    'ends_at', e.ends_at,
    'time_zone', e.time_zone,
    'all_day', e.all_day,
    'busy', e.busy,
    'private', e.private,
    'status', e.status,
    'rrule', e.rrule,
    'exdates', e.exdates,
    'parent', e.parent,
    'recurrence_id', e.recurrence_id,
    'created_at', e.created_at,
    'updated_at', e.updated_at
)::JSONB AS item
FROM calendars_events e
JOIN calendars c ON c.id = e.calendar
WHERE e.workspace = sqlc.arg(workspace)::UUID
  AND (c."owner" = sqlc.arg(user_id)::UUID OR e.created_by = sqlc.arg(user_id)::UUID)
  AND e.id > sqlc.arg(after)::UUID
ORDER BY e.id
LIMIT sqlc.arg(max_rows)::INT;

-- name: SelectExportAttendance :many
--
-- Their answers to the events they are invited to.
--
SELECT jsonb_build_object(
    'event', a.event, 'title', e.title, 'starts_at', e.starts_at, 'occurrence', a.occurrence,
    'answer', a.answer, 'comment', a.comment, 'answered_at', a.answered_at
)::JSONB AS item
FROM calendars_attendees a
JOIN calendars_events e ON e.id = a.event
WHERE a.workspace = sqlc.arg(workspace)::UUID AND a."user" = sqlc.arg(user_id)::UUID
ORDER BY e.starts_at, a.event, a.occurrence;

-- name: SelectExportActivity :many
SELECT a.id, jsonb_build_object(
    'id', a.id, 'project', jsonb_build_object('id', p.id, 'name', p.name), 'subject', a.subject,
    'subject_id', a.subject_id, 'action', a.action, 'details', a.details, 'created_at', a.created_at
)::JSONB AS item
FROM projects_activities a
JOIN projects p ON p.id = a.project
WHERE p.workspace = sqlc.arg(workspace)::UUID
  AND a."user" = sqlc.arg(user_id)::UUID
  AND a.id > sqlc.arg(after)::UUID
ORDER BY a.id
LIMIT sqlc.arg(max_rows)::INT;

-- name: SelectExportNotifications :many
SELECT n.id, jsonb_build_object(
    'id', n.id, 'kind', n.kind, 'data', n.data, 'created_at', n.created_at, 'read_at', n.read_at
)::JSONB AS item
FROM notifications n
WHERE n.workspace = sqlc.arg(workspace)::UUID
  AND n."user" = sqlc.arg(user_id)::UUID
  AND n.id > sqlc.arg(after)::UUID
ORDER BY n.id
LIMIT sqlc.arg(max_rows)::INT;

-- name: SelectExportSettings :one
--
-- Their preferences in the workspace: notification and chat emails, each
-- chat's notifications, each calendar's display.
--
SELECT jsonb_build_object(
    'notifications_email', (
        SELECT jsonb_build_object('mode', p.mode, 'daily_time', p.daily_time, 'batched_per_day', p.batched_per_day)
        FROM notifications_email_prefs p
        WHERE p.workspace = sqlc.arg(workspace)::UUID AND p."user" = sqlc.arg(user_id)::UUID
    ),
    'chats_email', (
        SELECT jsonb_build_object('mode', p.mode)
        FROM chats_email_prefs p
        WHERE p.workspace = sqlc.arg(workspace)::UUID AND p."user" = sqlc.arg(user_id)::UUID
    ),
    'chats', COALESCE((
        SELECT jsonb_agg(jsonb_build_object(
            'chat', c.id, 'name', c.name, 'kind', c.kind, 'notify', cm.notify, 'muted', cm.muted,
            'muted_until', cm.muted_until, 'hidden', cm.hidden
        ) ORDER BY c.id)
        FROM chats_members cm
        JOIN chats c ON c.workspace = cm.workspace AND c.id = cm.chat
        WHERE cm.workspace = sqlc.arg(workspace)::UUID AND cm."user" = sqlc.arg(user_id)::UUID
    ), '[]'::JSONB),
    'calendars', COALESCE((
        SELECT jsonb_agg(jsonb_build_object(
            'calendar', c.id, 'name', c.name, 'hidden', p.hidden, 'color', p.color
        ) ORDER BY c.id)
        FROM calendars_prefs p
        JOIN calendars c ON c.id = p.calendar
        WHERE p.workspace = sqlc.arg(workspace)::UUID AND p."user" = sqlc.arg(user_id)::UUID
    ), '[]'::JSONB)
)::JSONB AS item;

-- name: SelectExportFiles :many
--
-- The files they uploaded, ready, and their profile picture in the
-- workspace.
--
SELECT f.* FROM files f
WHERE f.workspace = sqlc.arg(workspace)::UUID
  AND f.status = 'ready'
  AND (
      f.uploader = sqlc.arg(user_id)::UUID
      OR f.id = (
          SELECT uw.picture FROM users_workspaces uw
          WHERE uw.workspace = sqlc.arg(workspace)::UUID AND uw."user" = sqlc.arg(user_id)::UUID
      )
  )
  AND f.id > sqlc.arg(after)::UUID
ORDER BY f.id
LIMIT sqlc.arg(max_rows)::INT;
