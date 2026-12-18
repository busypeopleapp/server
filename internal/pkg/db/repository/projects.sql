-- name: InsertProject :one
INSERT INTO projects
(
    name,         -- $1
    workspace,    -- $2
    description,  -- $3 (nullable)
    lucide_icon,  -- $4 (nullable)
    private,      -- $5
    slug,         -- $6
    milestones_enabled, -- $7
    sprints_enabled,
    sprint_start_day,
    sprint_length_days,
    sprint_begin_date,
    project_group,
    statuses_from_group -- a project created in a group inherits its statuses
)
VALUES (
    $1, $2, $3, $4, $5, $6, $7,
    sqlc.arg(sprints_enabled)::BOOLEAN,
    sqlc.narg(sprint_start_day)::SMALLINT,
    sqlc.narg(sprint_length_days)::INTEGER,
    sqlc.narg(sprint_begin_date)::DATE,
    sqlc.narg(project_group)::UUID,
    sqlc.narg(project_group)::UUID IS NOT NULL
)
RETURNING *;

-- name: SelectProjectByID :one
--
-- `member_count` is the total number of effective members of this
-- project (`projects_members`: its own and its group's, admins
-- included). `admin_count` is the subset with `is_admin = TRUE`. `opened_tasks_count` is the number
-- of tasks (top-level + sub-tasks) that are neither archived nor
-- completed — i.e. active work. Counts run as correlated subqueries
-- so they use the existing per-table project indexes, and the SELECT
-- does not need a GROUP BY.
--
SELECT
    sqlc.embed(p),
    (SELECT COUNT(1) FROM projects_members WHERE project = p.id) AS member_count,
    (SELECT COUNT(1) FROM projects_members WHERE project = p.id AND is_admin IS TRUE) AS admin_count,
    (SELECT COUNT(1) FROM tasks WHERE project = p.id AND archived_at IS NULL AND completed_at IS NULL) AS opened_tasks_count
FROM projects p
WHERE p.id = $1;

-- name: UpdateProject :one
--
-- All updatable columns COALESCE against their current value, so a
-- NULL `narg` (caller passed nil) means "no change". The application
-- layer's `*string` pointer convention maps nil → no change, while
-- a non-nil empty string is forwarded as-is and stored as "" in the
-- column (NOT NULL → "" semantics for `description` mirror what
-- `lucide_icon` already does).
--
UPDATE projects SET
    "name"        = COALESCE(sqlc.narg(name), projects.name),
    "description" = COALESCE(sqlc.narg(description), projects.description),
    "lucide_icon" = COALESCE(sqlc.narg(lucide_icon), projects.lucide_icon),
    "private"     = COALESCE(sqlc.narg(private)::BOOLEAN, projects.private),
    "slug"        = COALESCE(sqlc.narg(slug)::TEXT, projects.slug),
    "milestones_enabled" = COALESCE(sqlc.narg(milestones_enabled)::BOOLEAN, projects.milestones_enabled),
    "sprints_enabled"    = COALESCE(sqlc.narg(sprints_enabled)::BOOLEAN, projects.sprints_enabled),
    "sprint_start_day"   = COALESCE(sqlc.narg(sprint_start_day)::SMALLINT, projects.sprint_start_day),
    "sprint_length_days" = COALESCE(sqlc.narg(sprint_length_days)::INTEGER, projects.sprint_length_days),
    "sprint_begin_date"  = COALESCE(sqlc.narg(sprint_begin_date)::DATE, projects.sprint_begin_date),
    "updated_at"  = NOW()
WHERE id = $1
RETURNING *;

-- name: DeleteProject :exec
DELETE FROM projects WHERE id = $1;

-- name: SelectProjects :many
--
-- Optional filters (all nullable — NULL means "no filter"):
--   @name: partial match on project name (ILIKE %...%)
--   @archived: 'hide' (the default) leaves archived projects out,
--              'show' includes them, 'only' returns only them.
--   @project_group: only the projects of this group.
--   @without_group: when TRUE, only the projects in no group.
--
-- Visibility:
--   @caller: when provided AND @caller_is_ws_admin IS NOT TRUE,
--            private projects are hidden unless the caller is a
--            member of them, their own or through their group. Pass `caller_is_ws_admin = TRUE` to
--            short-circuit the visibility filter (workspace admins
--            see every project, private or not). A NULL @caller is
--            treated as "no logged-in user" and hides every private
--            project — used for service-to-service paths that should
--            not see private projects without explicitly opting in.
--
-- Always scoped to the given workspace. Returns per-project member /
-- admin / opened-tasks counts via correlated subqueries — see
-- SelectProjectByID for the same shape and rationale.
--
SELECT
    sqlc.embed(p),
    (SELECT COUNT(1) FROM projects_members WHERE project = p.id) AS member_count,
    (SELECT COUNT(1) FROM projects_members WHERE project = p.id AND is_admin IS TRUE) AS admin_count,
    (SELECT COUNT(1) FROM tasks WHERE project = p.id AND archived_at IS NULL AND completed_at IS NULL) AS opened_tasks_count,
    COUNT(1) OVER() AS full_count
FROM projects p
WHERE p.workspace = $1
  AND CASE WHEN sqlc.narg('name')::TEXT IS NOT NULL
    THEN p.name ILIKE ('%' || sqlc.narg('name')::TEXT || '%')
    ELSE TRUE END
  AND (
    p.private IS FALSE
    OR COALESCE(sqlc.narg('caller_is_ws_admin')::BOOLEAN, FALSE) IS TRUE
    OR (
      sqlc.narg('caller')::UUID IS NOT NULL
      AND EXISTS (
        SELECT 1 FROM projects_members pm
        WHERE pm.project = p.id
          AND pm."user" = sqlc.narg('caller')::UUID
      )
    )
  )
  AND (sqlc.narg('project_group')::UUID IS NULL OR p.project_group = sqlc.narg('project_group')::UUID)
  AND (COALESCE(sqlc.narg('without_group')::BOOLEAN, FALSE) IS FALSE OR p.project_group IS NULL)
  AND CASE sqlc.arg('archived')::TEXT
    WHEN 'only' THEN p.archived_at IS NOT NULL
    WHEN 'show' THEN TRUE
    ELSE p.archived_at IS NULL
  END
ORDER BY p.name ASC
LIMIT $2 OFFSET $3;

-- name: SetProjectArchived :one
--
-- Archives or unarchives a project. Archiving an archived project keeps
-- its first archiving date.
--
UPDATE projects SET
    archived_at = CASE WHEN sqlc.arg('archived')::BOOLEAN
        THEN COALESCE(archived_at, NOW())
        ELSE NULL END,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: CountProjectsInWorkspace :one
SELECT COUNT(1) FROM projects WHERE workspace = $1;

-- name: SelectProjectMemberIDs :many
--
-- Every member of a project, its own and its group's, to clear what is
-- cached per member.
--
SELECT "user" FROM projects_members WHERE project = $1;

-- name: CountActiveProjectMembers :one
SELECT COUNT(1) FROM projects_members WHERE project = $1;

-- name: SelectUserProjectInfos :one
--
-- A user's effective membership of a project, with where each right comes
-- from (see the projects_members view).
--
SELECT * FROM projects_members WHERE "user" = $1 AND project = $2;

-- name: SelectProjectAdmins :many
SELECT "user" FROM projects_members
  WHERE is_admin IS TRUE
    AND project = $1;

-- name: InsertUserProject :one
INSERT INTO users_projects ("user", project, is_admin)
VALUES ($1, $2, $3)
RETURNING *;

-- name: DeleteUserProject :execrows
--
-- Returns the number of deleted rows: 0 means the user was not a member,
-- which RemoveMember treats as a no-op.
--
DELETE FROM users_projects
WHERE "user" = $1 AND project = $2;

-- name: UpdateUserProjectAdmin :exec
UPDATE users_projects
SET is_admin = $3
WHERE "user" = $1 AND project = $2;

-- name: UpsertUserProjectAdmin :execrows
--
-- Makes a user an admin of the project's own members, adding them to them
-- when they are not one. Returns 0 when they already were an own admin.
--
INSERT INTO users_projects ("user", project, is_admin)
VALUES (sqlc.arg('user')::UUID, sqlc.arg(project)::UUID, TRUE)
ON CONFLICT ("user", project) DO UPDATE SET is_admin = TRUE
WHERE users_projects.is_admin IS FALSE;

-- name: SearchProjectMembers :many
--
-- Search the members of a project, with optional filters. Names are
-- read only from the workspace-specific row (`users_names` scoped to
-- @workspace) — the instance-level fallback is intentionally NOT
-- consulted here. Members without a workspace-specific name display as
-- empty strings; UIs are expected to fall back to the email column.
--
-- The `is_admin` column reflects PROJECT admin status, own or inherited
-- from the project's group (`projects_members`), and `direct`,
-- `direct_admin`, `group_member`, `group_admin` where it comes from —
-- distinct from SearchWorkspaceMembers, which reports the
-- workspace-admin flag.
--
-- Members removed from the workspace are left out: their project
-- membership is dormant until they are added back.
--
-- Project admins are sorted first, then by last_name / first_name / email
-- — so the first page of an unfiltered search is always the admin roster,
-- with non-admins paginated after. With @rank_patterns (a text search),
-- members where a word starts a field, or a word within it, come first
-- instead, then by name.
--
-- Optional filters (all nullable — NULL means "no filter"):
--   @words:   each word is found, case- and accent-insensitive, inside
--             first_name, last_name, nickname (workspace-specific only) or
--             the email (search_words_match).
--   @rank_patterns: the words escaped for regular expressions, to rank
--             the matches (search_words_start).
--   @email:   exact email match.
--   @admin:   when TRUE, restrict to project admins.
--   @user_ids: array of user ids — match any one of them (NULL or
--             empty means no filter).
--   @source:  'project' for the project's own members only, 'group' for
--             its group's only.
--
-- Indexes used:
--   join up                 users_projects_project_index for the project's own
--                          + projects_groups_members_pkey through the group
--   email exact match       users_email_unique          B-tree
--
SELECT
    sqlc.embed(u),
    up.is_admin,
    up.added_on,
    up.direct,
    up.direct_admin,
    up.group_member,
    up.group_admin,
    unw.title       AS title,
    unw.first_name  AS first_name,
    unw.middle_name AS middle_name,
    unw.last_name   AS last_name,
    unw.nickname    AS nickname,
    uw.position,
    uw.picture,
    uw.picture_color,
    COUNT(1) OVER() AS full_count
FROM users u
JOIN projects_members up ON up."user" = u.id AND up.project = $1
JOIN users_workspaces uw
    ON uw."user" = u.id
    AND uw.workspace = sqlc.arg(workspace)::UUID
    AND uw.active IS TRUE
LEFT JOIN users_names unw
    ON unw."user" = u.id
    AND unw.workspace = sqlc.arg(workspace)::UUID
WHERE
    (sqlc.narg('words')::TEXT[] IS NULL OR search_words_match(
        ARRAY[unw.first_name, unw.last_name, u.email, unw.nickname], sqlc.narg('words')::TEXT[]))
    AND CASE WHEN sqlc.narg('email')::TEXT IS NOT NULL
        THEN u.email = sqlc.narg('email')::TEXT
        ELSE TRUE END
    AND CASE WHEN COALESCE(sqlc.narg('admin')::BOOL, FALSE) IS TRUE
        THEN up.is_admin IS TRUE
        ELSE TRUE END
    AND (
        COALESCE(cardinality(sqlc.narg('user_ids')::UUID[]), 0) = 0
        OR u.id = ANY(sqlc.narg('user_ids')::UUID[])
    )
    AND CASE sqlc.narg('source')::TEXT
        WHEN 'project' THEN up.direct
        WHEN 'group' THEN up.group_member
        ELSE TRUE END
ORDER BY
    CASE WHEN sqlc.narg('rank_patterns')::TEXT[] IS NULL THEN 0
         WHEN search_words_start(ARRAY[unw.first_name, unw.last_name, u.email, unw.nickname],
                                 sqlc.narg('rank_patterns')::TEXT[]) THEN 0
         ELSE 1 END ASC,
    CASE WHEN sqlc.narg('rank_patterns')::TEXT[] IS NULL AND up.is_admin THEN 0 ELSE 1 END ASC,
    unw.last_name  ASC NULLS LAST,
    unw.first_name ASC NULLS LAST,
    u.email ASC
LIMIT $2 OFFSET $3;

-- name: RemapProjectLabelActivities :exec
--
-- Rewrites the `label` activities of a project to other categories and
-- values: @old_ids[i] becomes @new_ids[i]. Used when a move copies its
-- group's categories into the project.
--
UPDATE projects_activities a SET subject_id = m.new_id
FROM (SELECT UNNEST(sqlc.arg(old_ids)::UUID[]) AS old_id, UNNEST(sqlc.arg(new_ids)::UUID[]) AS new_id) m
WHERE a.project = sqlc.arg(project)::UUID AND a.subject = 'label' AND a.subject_id = m.old_id;

-- name: InsertProjectActivity :one
--
-- Records a single activity row. Activity rows are append-only — the
-- ID embeds the insertion millisecond (UUIDv7) so the ORDER BY id DESC
-- listing is also a chronological listing. `@details` is the optional
-- free-form discriminator for update-style activities (e.g. "status",
-- "due_date", "description"); NULL when the action is self-describing.
-- `@parent` is the new parent task of a move (details "parent"), NULL
-- when the task was made a task of its own. `@thread` is the comment
-- thread a `comment` activity opened. `@previous_milestone` and
-- `@previous_sprint` are the milestone and the sprint a task left; the
-- milestone's name is copied as it is now. `@status_from` and
-- `@status_to` are the statuses a status change left and reached (NULL
-- for todo), their names copied as they are now.
--
INSERT INTO projects_activities (
    "user", project, subject, subject_id, action, details, via_app, via_app_name, parent, thread,
    previous_milestone, previous_milestone_name, previous_sprint,
    status_from, status_from_name, status_to, status_to_name
)
VALUES (
    -- The author is always given: it is only cleared later, when they are
    -- erased from the workspace.
    sqlc.arg('user')::UUID, sqlc.arg(project), sqlc.arg(subject), sqlc.arg(subject_id), sqlc.arg(action),
    sqlc.narg('details')::TEXT, sqlc.narg(via_app)::UUID, sqlc.narg(via_app_name)::TEXT,
    sqlc.narg(parent)::UUID, sqlc.narg(thread)::UUID,
    sqlc.narg(previous_milestone)::UUID,
    (SELECT m.name FROM projects_milestones m WHERE m.id = sqlc.narg(previous_milestone)::UUID),
    sqlc.narg(previous_sprint)::INT,
    sqlc.narg(status_from)::UUID,
    (SELECT s.name FROM tasks_statuses s WHERE s.id = sqlc.narg(status_from)::UUID),
    sqlc.narg(status_to)::UUID,
    (SELECT s.name FROM tasks_statuses s WHERE s.id = sqlc.narg(status_to)::UUID)
)
RETURNING *;

-- name: SelectProjectActivities :many
--
-- Returns the latest activities of a project, ordered newest first
-- (`id DESC`). Uses the `projects_activities_project_index` covering
-- index `(project, id DESC)` so paging is index-only. When @subject_id
-- is supplied, the planner can swap in `projects_activities_subject_index`
-- `(subject, subject_id, id DESC)` instead — `subject_id` is highly
-- selective so that index lookup is the fastest path.
--
-- Optional filters (NULL means "no filter"):
--   @subject:    restrict to one subject kind (task / sub_task / milestone / ...).
--   @subject_id: restrict to one entity of that subject kind. Only
--                meaningful when @subject is also supplied; the caller
--                layer enforces that pairing.
--   @since:      only return activities strictly newer than this id.
--                Pair with `LIMIT` to bound how much catch-up is returned;
--                when the gap exceeds LIMIT, the oldest missed entries are
--                cut off (DESC ordering keeps the most recent).
--   @since_date: only return activities created at or after this
--                timestamp (inclusive). Composes with @since (both
--                apply).
--
-- `parent_number` and `parent_name` describe the activity's parent task
-- (moves), NULL once that task is deleted.
--
SELECT a.*, pt.number AS parent_number, pt.name AS parent_name, COUNT(1) OVER() AS full_count
FROM projects_activities a
LEFT JOIN tasks pt ON pt.id = a.parent
WHERE a.project = $1
  AND (sqlc.narg('subject')::project_activity_subject IS NULL OR a.subject = sqlc.narg('subject')::project_activity_subject)
  AND (sqlc.narg('subject_id')::UUID IS NULL OR a.subject_id = sqlc.narg('subject_id')::UUID)
  AND (sqlc.narg('since')::UUID IS NULL OR a.id > sqlc.narg('since')::UUID)
  AND (sqlc.narg('since_date')::TIMESTAMPTZ IS NULL OR a.created_at >= sqlc.narg('since_date')::TIMESTAMPTZ)
ORDER BY a.id DESC
LIMIT $2 OFFSET $3;

-- name: CountProjectActivities :one
--
-- Counts the activities of a project matching the same optional filters
-- as SelectProjectActivities (see there), without pagination.
--
SELECT COUNT(1) AS count
FROM projects_activities a
WHERE a.project = $1
  AND (sqlc.narg('subject')::project_activity_subject IS NULL OR a.subject = sqlc.narg('subject')::project_activity_subject)
  AND (sqlc.narg('subject_id')::UUID IS NULL OR a.subject_id = sqlc.narg('subject_id')::UUID)
  AND (sqlc.narg('since')::UUID IS NULL OR a.id > sqlc.narg('since')::UUID)
  AND (sqlc.narg('since_date')::TIMESTAMPTZ IS NULL OR a.created_at >= sqlc.narg('since_date')::TIMESTAMPTZ);

-- name: DeleteProjectActivitiesBefore :execrows
--
-- Retention sweep — drops every activity row strictly older than the
-- supplied cutoff. Driven by the projects retention cleaner.
--
DELETE FROM projects_activities WHERE created_at < $1;

-- name: SelectUserProjectsInWorkspace :many
--
-- Lists the projects of a workspace the given user is a member of, their
-- own or through their group,
-- with per-project member / admin / opened-tasks counts (matching
-- SelectProjectByID's shape so the domain layer can build a fully
-- populated `Project` read-model).
--
SELECT
    sqlc.embed(p),
    (SELECT COUNT(1) FROM projects_members WHERE project = p.id) AS member_count,
    (SELECT COUNT(1) FROM projects_members WHERE project = p.id AND is_admin IS TRUE) AS admin_count,
    (SELECT COUNT(1) FROM tasks WHERE project = p.id AND archived_at IS NULL AND completed_at IS NULL) AS opened_tasks_count
FROM projects p
JOIN projects_members up ON up.project = p.id
WHERE up."user" = $1
  AND p.workspace = $2
ORDER BY p.name ASC;

-- name: SelectProjectIDBySlug :one
--
-- Resolves a project slug within a workspace; the caller then loads the
-- project by id (cached).
--
SELECT id FROM projects
WHERE workspace = sqlc.arg(workspace)::UUID AND slug = sqlc.arg(slug)::TEXT;

-- name: SelectProjectSlugsLike :many
--
-- Slugs of the workspace's projects that are @base or @base followed by
-- a -suffix. Used to pick a free slug on creation (base, base-2, ...).
-- Slugs only hold [a-z0-9-], so LIKE needs no escaping.
--
SELECT slug
FROM projects
WHERE workspace = sqlc.arg(workspace)::UUID
  AND (slug = sqlc.arg(base)::TEXT OR slug LIKE sqlc.arg(base)::TEXT || '-%');

-- name: LockWorkspaceProjects :exec
--
-- Locks the workspace row for the rest of the transaction. Project
-- creation and project slug changes take it, so two of them can't pick
-- the same slug at once.
--
SELECT id FROM workspaces WHERE id = $1 FOR UPDATE;

-- name: MoveSprintOpenTasks :execrows
--
-- Closing sprint @sprint: its open tasks (neither completed nor archived)
-- move to the next sprint. Completed and archived ones stay, as the
-- record of the closed sprint.
--
UPDATE tasks
SET sprint = sprint + 1, updated_at = NOW()
WHERE project = sqlc.arg(project)::UUID
  AND sprint = sqlc.arg(sprint)::INTEGER
  AND completed_at IS NULL
  AND archived_at IS NULL;

-- name: AdvanceProjectSprint :one
--
-- Makes the sprint after @sprint current. Guarded on @sprint still being
-- current, so a concurrent close can't skip a sprint (no row ⇒ the
-- caller lost the race).
--
UPDATE projects
SET current_sprint = current_sprint + 1, updated_at = NOW()
WHERE id = sqlc.arg(id)::UUID AND current_sprint = sqlc.arg(sprint)::INTEGER
RETURNING current_sprint;

-- name: SelectPrivateProjectAudience :many
--
-- Who may see a private project live: its members, its own and its
-- group's, and the workspace's admins.
--
SELECT pm."user" FROM projects_members pm WHERE pm.project = sqlc.arg(project)::UUID
UNION
SELECT uw."user" FROM users_workspaces uw
WHERE uw.workspace = sqlc.arg(workspace)::UUID AND uw.is_admin AND uw.active;

-- name: SelectProjectLiveScope :one
--
-- What decides who receives a project's live events, read in the
-- transaction of the change.
--
SELECT workspace, private FROM projects WHERE id = sqlc.arg(id)::UUID;
