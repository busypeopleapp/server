--
-- "Start here" pages (internal/pkg/documents): the pages a workspace's
-- admins pin for newcomers, by position.
--

-- name: PinStartHere :one
--
-- Pins a page of a workspace last, unless pinned already, while fewer than
-- @max are pinned. Returns whether it is pinned now.
--
WITH pinned AS (
    INSERT INTO documents_start_here (workspace, document, position, pinned_by)
    SELECT sqlc.arg(workspace)::UUID, sqlc.arg(document)::UUID,
           COALESCE((SELECT MAX(position) + 1 FROM documents_start_here WHERE workspace = sqlc.arg(workspace)::UUID), 0),
           sqlc.narg(pinned_by)::UUID
    WHERE (SELECT COUNT(1) FROM documents_start_here WHERE workspace = sqlc.arg(workspace)::UUID) < sqlc.arg(max)::INTEGER
    ON CONFLICT (workspace, document) DO NOTHING
    RETURNING document
)
SELECT EXISTS (SELECT 1 FROM pinned)
    OR EXISTS (SELECT 1 FROM documents_start_here
               WHERE workspace = sqlc.arg(workspace)::UUID AND document = sqlc.arg(document)::UUID) AS pinned;

-- name: UnpinStartHere :exec
DELETE FROM documents_start_here WHERE workspace = sqlc.arg(workspace)::UUID AND document = sqlc.arg(document)::UUID;

-- name: SelectStartHereIDs :many
--
-- The pages pinned in a workspace, by position, trashed or not.
--
SELECT document FROM documents_start_here WHERE workspace = sqlc.arg(workspace)::UUID ORDER BY position, pinned_at;

-- name: SetStartHereOrder :exec
--
-- Orders the pinned pages of a workspace as @documents lists them.
--
UPDATE documents_start_here s SET position = o.n
FROM unnest(sqlc.arg(documents)::UUID[]) WITH ORDINALITY AS o(document, n)
WHERE s.workspace = sqlc.arg(workspace)::UUID AND s.document = o.document;

-- name: SelectStartHere :many
--
-- The pinned pages of a workspace, not trashed, the viewer can see (as
-- SelectDocuments), by position.
--
SELECT d.*
FROM documents_start_here s
JOIN documents d ON d.id = s.document
WHERE s.workspace = sqlc.arg(workspace)::UUID
  AND d.profile = 'page'
  AND d.trashed_at IS NULL
  AND (sqlc.arg('all_visible')::BOOLEAN
       OR (NOT d.restricted AND d.folder = ANY(sqlc.arg('visible_folders')::UUID[]))
       OR EXISTS (SELECT 1 FROM documents_owners o WHERE o.document = d.id AND o."user" = sqlc.arg('viewer')::UUID)
       OR EXISTS (
           SELECT 1 FROM documents_acl a
           WHERE a.document = d.id
             AND (a.principal = 'workspace_members'
                  OR a.principal_user = sqlc.arg('viewer')::UUID
                  OR a.principal_group = ANY(sqlc.arg('viewer_groups')::UUID[])
                  OR (a.principal = 'project_members' AND a.principal_project = ANY(sqlc.arg('viewer_projects')::UUID[]))
                  OR (a.principal = 'project_admins' AND a.principal_project = ANY(sqlc.arg('viewer_admin_projects')::UUID[]))
                  OR a.principal_chat = ANY(sqlc.arg('viewer_chats')::UUID[]))))
ORDER BY s.position, s.pinned_at;

-- name: SelectStartHereAll :many
--
-- Every page pinned in a workspace, trashed or not, by position.
--
SELECT d.*
FROM documents_start_here s
JOIN documents d ON d.id = s.document
WHERE s.workspace = sqlc.arg(workspace)::UUID
ORDER BY s.position, s.pinned_at;

-- name: PinTeamStartHere :one
--
-- Pins a page last in the list of a group or a project (@team, the one of
-- @group and @project given), unless pinned already, while fewer than
-- @max are pinned. Returns whether it is pinned now.
--
WITH pinned AS (
    INSERT INTO documents_start_here_teams (workspace, "group", project, document, position, pinned_by)
    SELECT sqlc.arg(workspace)::UUID, sqlc.narg(group_id)::UUID, sqlc.narg(project_id)::UUID, sqlc.arg(document)::UUID,
           COALESCE((SELECT MAX(position) + 1 FROM documents_start_here_teams
                     WHERE COALESCE("group", project) = sqlc.arg(team)::UUID), 0),
           sqlc.narg(pinned_by)::UUID
    WHERE (SELECT COUNT(1) FROM documents_start_here_teams
           WHERE COALESCE("group", project) = sqlc.arg(team)::UUID) < sqlc.arg(max)::INTEGER
    ON CONFLICT DO NOTHING
    RETURNING document
)
SELECT EXISTS (SELECT 1 FROM pinned)
    OR EXISTS (SELECT 1 FROM documents_start_here_teams
               WHERE COALESCE("group", project) = sqlc.arg(team)::UUID AND document = sqlc.arg(document)::UUID) AS pinned;

-- name: UnpinTeamStartHere :exec
DELETE FROM documents_start_here_teams
WHERE COALESCE("group", project) = sqlc.arg(team)::UUID AND document = sqlc.arg(document)::UUID;

-- name: SelectTeamStartHereIDs :many
--
-- The pages pinned for a group or a project, by position, trashed or not.
--
SELECT document FROM documents_start_here_teams
WHERE COALESCE("group", project) = sqlc.arg(team)::UUID
ORDER BY position, pinned_at;

-- name: SetTeamStartHereOrder :exec
--
-- Orders the pages pinned for a group or a project as @documents lists
-- them.
--
UPDATE documents_start_here_teams s SET position = o.n
FROM unnest(sqlc.arg(documents)::UUID[]) WITH ORDINALITY AS o(document, n)
WHERE COALESCE(s."group", s.project) = sqlc.arg(team)::UUID AND s.document = o.document;

-- name: SelectTeamStartHereAll :many
--
-- Every page pinned for a group or a project, trashed or not, by
-- position.
--
SELECT d.*
FROM documents_start_here_teams s
JOIN documents d ON d.id = s.document
WHERE COALESCE(s."group", s.project) = sqlc.arg(team)::UUID
ORDER BY s.position, s.pinned_at;

-- name: SelectTeamStartHere :many
--
-- The pages pinned for a group or a project, not trashed, the viewer can
-- see (as SelectDocuments), by position.
--
SELECT d.*
FROM documents_start_here_teams s
JOIN documents d ON d.id = s.document
WHERE COALESCE(s."group", s.project) = sqlc.arg(team)::UUID
  AND d.workspace = sqlc.arg(workspace)::UUID
  AND d.profile = 'page'
  AND d.trashed_at IS NULL
  AND (sqlc.arg('all_visible')::BOOLEAN
       OR (NOT d.restricted AND d.folder = ANY(sqlc.arg('visible_folders')::UUID[]))
       OR EXISTS (SELECT 1 FROM documents_owners o WHERE o.document = d.id AND o."user" = sqlc.arg('viewer')::UUID)
       OR EXISTS (
           SELECT 1 FROM documents_acl a
           WHERE a.document = d.id
             AND (a.principal = 'workspace_members'
                  OR a.principal_user = sqlc.arg('viewer')::UUID
                  OR a.principal_group = ANY(sqlc.arg('viewer_groups')::UUID[])
                  OR (a.principal = 'project_members' AND a.principal_project = ANY(sqlc.arg('viewer_projects')::UUID[]))
                  OR (a.principal = 'project_admins' AND a.principal_project = ANY(sqlc.arg('viewer_admin_projects')::UUID[]))
                  OR a.principal_chat = ANY(sqlc.arg('viewer_chats')::UUID[]))))
ORDER BY s.position, s.pinned_at;

-- name: SelectHomeStartHere :many
--
-- What the viewer reads first, one row per page and list: the workspace's
-- pages, then those of each group the viewer is in (by name), then those
-- of each of the viewer's projects not archived (by name), each list in
-- its own order. Only pages not trashed the viewer can see (as
-- SelectDocuments). A page in several lists has a row for each.
--
WITH lists AS (
    SELECT 0 AS list_rank, ''::TEXT AS list_name, NULL::UUID AS team, 'workspace'::TEXT AS kind,
           ''::TEXT AS team_name, ''::TEXT AS team_slug, s.document, s.position, s.pinned_at
    FROM documents_start_here s
    WHERE s.workspace = sqlc.arg(workspace)::UUID
    UNION ALL
    SELECT 1, LOWER(g.name), g.id, 'group', g.name, '', s.document, s.position, s.pinned_at
    FROM documents_start_here_teams s
    JOIN workspaces_groups g ON g.id = s."group"
    JOIN workspaces_groups_members gm ON gm."group" = g.id AND gm."user" = sqlc.arg('viewer')::UUID
    WHERE s.workspace = sqlc.arg(workspace)::UUID
    UNION ALL
    SELECT 2, LOWER(p.name), p.id, 'project', p.name, p.slug, s.document, s.position, s.pinned_at
    FROM documents_start_here_teams s
    JOIN projects p ON p.id = s.project AND p.archived_at IS NULL
    JOIN projects_members up ON up.project = p.id AND up."user" = sqlc.arg('viewer')::UUID
    WHERE s.workspace = sqlc.arg(workspace)::UUID
)
SELECT l.kind, l.team, l.team_name, l.team_slug, sqlc.embed(d)
FROM lists l
JOIN documents d ON d.id = l.document
WHERE d.workspace = sqlc.arg(workspace)::UUID
  AND d.profile = 'page'
  AND d.trashed_at IS NULL
  AND (sqlc.arg('all_visible')::BOOLEAN
       OR (NOT d.restricted AND d.folder = ANY(sqlc.arg('visible_folders')::UUID[]))
       OR EXISTS (SELECT 1 FROM documents_owners o WHERE o.document = d.id AND o."user" = sqlc.arg('viewer')::UUID)
       OR EXISTS (
           SELECT 1 FROM documents_acl a
           WHERE a.document = d.id
             AND (a.principal = 'workspace_members'
                  OR a.principal_user = sqlc.arg('viewer')::UUID
                  OR a.principal_group = ANY(sqlc.arg('viewer_groups')::UUID[])
                  OR (a.principal = 'project_members' AND a.principal_project = ANY(sqlc.arg('viewer_projects')::UUID[]))
                  OR (a.principal = 'project_admins' AND a.principal_project = ANY(sqlc.arg('viewer_admin_projects')::UUID[]))
                  OR a.principal_chat = ANY(sqlc.arg('viewer_chats')::UUID[]))))
ORDER BY l.list_rank, l.list_name, l.team, l.position, l.pinned_at;
