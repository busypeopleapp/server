--
-- Pulse (internal/pkg/pulse): what changed in a workspace, and its figures.
--

-- name: SelectWorkspaceActivity :many
--
-- The latest events of a workspace the viewer may see, newest first, after
-- @since when set:
--   task.created, task.completed, task.closed, task.reopened (projects_activities of
--     top-level tasks still there), sprint.started, sprint.closed,
--     milestone.completed: in the projects the viewer is a member of;
--   page.created (documents) and page.published (an approval, by a
--     member or a guest): pages not trashed the viewer can see (as
--     SelectDocuments);
--   member.joined: active members, when they joined.
-- An approval or a member joining has no id: theirs is a UUID (version 7,
-- for IDV7) made from what identifies it, the same at each read.
-- Columns that may be missing are empty ('' or 0): project_id outside
-- projects, actor without one (a page from an import, an approval by a
-- guest, a member erased from the workspace), target_id for a sprint, target_number but for tasks and sprints,
-- guest_id and guest_name but for a guest's approval.
--
WITH items AS (
    SELECT a.id,
           (CASE
                WHEN a.subject = 'task' AND a.action = 'create' THEN 'task.created'
                WHEN a.subject = 'task' AND a.details = 'reopened' THEN 'task.reopened'
                WHEN a.subject = 'task' AND a.action = 'close' THEN 'task.closed'
                WHEN a.subject = 'task' THEN 'task.completed'
                WHEN a.subject = 'sprint' AND a.action = 'create' THEN 'sprint.started'
                WHEN a.subject = 'sprint' THEN 'sprint.closed'
                ELSE 'milestone.completed'
            END)::TEXT AS type,
           COALESCE(a."user"::TEXT, '')::TEXT AS actor,
           a.created_at AS at,
           p.id::TEXT AS project_id, p.name::TEXT AS project_name, p.slug::TEXT AS project_slug,
           (CASE a.subject WHEN 'task' THEN 'task' WHEN 'sprint' THEN 'sprint' ELSE 'milestone' END)::TEXT
               AS target_kind,
           (CASE WHEN a.subject = 'sprint' THEN '' ELSE a.subject_id::TEXT END)::TEXT AS target_id,
           COALESCE(t.name, m.name, '')::TEXT AS target_name,
           (CASE
                WHEN a.subject = 'task' THEN t.number
                WHEN a.subject = 'sprint' AND a.details ~ '^[0-9]+$' THEN a.details::BIGINT
                ELSE 0
            END)::BIGINT AS target_number,
           ''::TEXT AS guest_id, ''::TEXT AS guest_name
    FROM projects_activities a
    JOIN projects p ON p.id = a.project AND p.workspace = sqlc.arg(workspace)::UUID
    JOIN projects_members up ON up.project = p.id AND up."user" = sqlc.arg('viewer')::UUID
    LEFT JOIN tasks t ON a.subject = 'task' AND t.id = a.subject_id
    LEFT JOIN projects_milestones m ON a.subject = 'milestone' AND m.id = a.subject_id
    WHERE (sqlc.narg(since)::TIMESTAMPTZ IS NULL OR a.created_at > sqlc.narg(since)::TIMESTAMPTZ)
      AND ((a.subject = 'task' AND a.action IN ('create', 'complete', 'close') AND t.id IS NOT NULL)
           OR (a.subject = 'sprint' AND a.action IN ('create', 'complete'))
           OR (a.subject = 'milestone' AND a.action = 'complete' AND a.details IS DISTINCT FROM 'reopened'
               AND m.id IS NOT NULL))
    UNION ALL
    SELECT d.id, 'page.created', COALESCE(d.created_by::TEXT, ''), d.created_at, '', '', '',
           'document', d.id::TEXT, d.name::TEXT, 0, '', ''
    FROM documents d
    WHERE d.workspace = sqlc.arg(workspace)::UUID AND d.profile = 'page' AND d.trashed_at IS NULL
      AND (sqlc.narg(since)::TIMESTAMPTZ IS NULL OR d.created_at > sqlc.narg(since)::TIMESTAMPTZ)
      AND (sqlc.arg('all_visible')::BOOLEAN
           OR (NOT d.restricted AND d.folder = ANY(sqlc.arg('visible_folders')::UUID[]))
           OR EXISTS (SELECT 1 FROM documents_owners o WHERE o.document = d.id AND o."user" = sqlc.arg('viewer')::UUID)
           OR EXISTS (
               SELECT 1 FROM documents_acl acl
               WHERE acl.document = d.id
                 AND (acl.principal = 'workspace_members'
                      OR acl.principal_user = sqlc.arg('viewer')::UUID
                      OR acl.principal_group = ANY(sqlc.arg('viewer_groups')::UUID[])
                      OR (acl.principal = 'project_members' AND acl.principal_project = ANY(sqlc.arg('viewer_projects')::UUID[]))
                      OR (acl.principal = 'project_admins' AND acl.principal_project = ANY(sqlc.arg('viewer_admin_projects')::UUID[]))
                      OR acl.principal_chat = ANY(sqlc.arg('viewer_chats')::UUID[]))))
    UNION ALL
    SELECT overlay(overlay(md5('approval:' || ap.document || ':' || ap.version || ':' || ap."user")
                   placing '7' from 13) placing '8' from 17)::UUID, 'page.published',
           ap."user"::TEXT, ap.created_at, '', '', '', 'document', d.id::TEXT, d.name::TEXT, 0, '', ''
    FROM documents_approvals ap
    JOIN documents d ON d.id = ap.document
    WHERE d.workspace = sqlc.arg(workspace)::UUID AND d.profile = 'page' AND d.trashed_at IS NULL
      AND ap.decision = 'approved'
      AND (sqlc.narg(since)::TIMESTAMPTZ IS NULL OR ap.created_at > sqlc.narg(since)::TIMESTAMPTZ)
      AND (sqlc.arg('all_visible')::BOOLEAN
           OR (NOT d.restricted AND d.folder = ANY(sqlc.arg('visible_folders')::UUID[]))
           OR EXISTS (SELECT 1 FROM documents_owners o WHERE o.document = d.id AND o."user" = sqlc.arg('viewer')::UUID)
           OR EXISTS (
               SELECT 1 FROM documents_acl acl
               WHERE acl.document = d.id
                 AND (acl.principal = 'workspace_members'
                      OR acl.principal_user = sqlc.arg('viewer')::UUID
                      OR acl.principal_group = ANY(sqlc.arg('viewer_groups')::UUID[])
                      OR (acl.principal = 'project_members' AND acl.principal_project = ANY(sqlc.arg('viewer_projects')::UUID[]))
                      OR (acl.principal = 'project_admins' AND acl.principal_project = ANY(sqlc.arg('viewer_admin_projects')::UUID[]))
                      OR acl.principal_chat = ANY(sqlc.arg('viewer_chats')::UUID[]))))
    UNION ALL
    SELECT overlay(overlay(md5('guest-approval:' || ap.document || ':' || ap.version || ':' || ap.guest)
                   placing '7' from 13) placing '8' from 17)::UUID, 'page.published',
           '', ap.created_at, '', '', '', 'document', d.id::TEXT, d.name::TEXT, 0,
           ap.guest::TEXT, ap.name
    FROM documents_guests_approvals ap
    JOIN documents d ON d.id = ap.document
    WHERE ap.decision = 'approved' AND d.workspace = sqlc.arg(workspace)::UUID AND d.profile = 'page' AND d.trashed_at IS NULL
      AND (sqlc.narg(since)::TIMESTAMPTZ IS NULL OR ap.created_at > sqlc.narg(since)::TIMESTAMPTZ)
      AND (sqlc.arg('all_visible')::BOOLEAN
           OR (NOT d.restricted AND d.folder = ANY(sqlc.arg('visible_folders')::UUID[]))
           OR EXISTS (SELECT 1 FROM documents_owners o WHERE o.document = d.id AND o."user" = sqlc.arg('viewer')::UUID)
           OR EXISTS (
               SELECT 1 FROM documents_acl acl
               WHERE acl.document = d.id
                 AND (acl.principal = 'workspace_members'
                      OR acl.principal_user = sqlc.arg('viewer')::UUID
                      OR acl.principal_group = ANY(sqlc.arg('viewer_groups')::UUID[])
                      OR (acl.principal = 'project_members' AND acl.principal_project = ANY(sqlc.arg('viewer_projects')::UUID[]))
                      OR (acl.principal = 'project_admins' AND acl.principal_project = ANY(sqlc.arg('viewer_admin_projects')::UUID[]))
                      OR acl.principal_chat = ANY(sqlc.arg('viewer_chats')::UUID[]))))
    UNION ALL
    SELECT overlay(overlay(md5('member:' || uw."user" || ':' || uw.workspace) placing '7' from 13)
                   placing '8' from 17)::UUID, 'member.joined', uw."user"::TEXT, uw.added_on,
           '', '', '', 'member', uw."user"::TEXT,
           COALESCE(CASE WHEN sqlc.arg(use_nicknames)::BOOLEAN
                         THEN NULLIF(TRIM(COALESCE(w.nickname, i.nickname)), '') END,
                    NULLIF(TRIM(CONCAT_WS(' ', COALESCE(w.first_name, i.first_name), COALESCE(w.last_name, i.last_name))), ''),
                    u.email)::TEXT,
           0, '', ''
    FROM users_workspaces uw
    JOIN users u ON u.id = uw."user"
    LEFT JOIN users_names w ON w."user" = uw."user" AND w.workspace = uw.workspace
    LEFT JOIN users_names i ON i."user" = uw."user" AND i.workspace IS NULL
    WHERE uw.workspace = sqlc.arg(workspace)::UUID AND uw.active
      AND (sqlc.narg(since)::TIMESTAMPTZ IS NULL OR uw.added_on > sqlc.narg(since)::TIMESTAMPTZ)
)
SELECT items.*, COUNT(1) OVER() AS full_count
FROM items
ORDER BY at DESC, id DESC
LIMIT $1 OFFSET $2;

-- name: SelectProjectsPulse :many
--
-- The projects of a workspace a member is a member of, not archived, most
-- recently active first (their latest activity, else their last change),
-- with their open tasks (neither completed nor archived, sub-tasks
-- included), their tasks completed in [@week_start, @week_end), and the
-- tasks of their current sprint, all and done (completed or archived) as
-- CountSprintTasks counts them.
--
SELECT
    sqlc.embed(p),
    (SELECT COUNT(1) FROM tasks t
     WHERE t.project = p.id AND t.completed_at IS NULL AND t.archived_at IS NULL) AS open_tasks,
    (SELECT COUNT(1) FROM tasks t
     WHERE t.project = p.id AND t.completed_at >= sqlc.arg(week_start)::TIMESTAMPTZ
       AND t.completed_at < sqlc.arg(week_end)::TIMESTAMPTZ) AS done_this_week,
    (SELECT COUNT(1) FROM tasks t WHERE t.project = p.id AND t.sprint = p.current_sprint) AS sprint_tasks,
    (SELECT COUNT(1) FROM tasks t
     WHERE t.project = p.id AND t.sprint = p.current_sprint
       AND (t.completed_at IS NOT NULL OR t.archived_at IS NOT NULL)) AS sprint_done_tasks,
    GREATEST(p.updated_at, COALESCE((SELECT MAX(a.created_at) FROM projects_activities a WHERE a.project = p.id),
                                    p.updated_at))::TIMESTAMPTZ AS active_at
FROM projects p
JOIN projects_members up ON up.project = p.id AND up."user" = sqlc.arg(member)::UUID
WHERE p.workspace = sqlc.arg(workspace)::UUID AND p.archived_at IS NULL
ORDER BY active_at DESC, p.id;
