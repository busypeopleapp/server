-- Project groups: a workspace's projects can be grouped, a project in one
-- group at most. A group has its own members and admins, which each of its
-- projects inherits (see the projects_members view). See
-- internal/pkg/projects/README.md.

-- name: InsertProjectGroup :one
INSERT INTO projects_groups (workspace, name, slug, description, lucide_icon, private)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(name)::TEXT,
    sqlc.arg(slug)::TEXT,
    sqlc.narg(description)::TEXT,
    sqlc.narg(lucide_icon)::TEXT,
    sqlc.arg(private)::BOOLEAN
)
RETURNING *;

-- name: UpdateProjectGroup :one
--
-- A NULL `narg` leaves its column unchanged.
--
UPDATE projects_groups SET
    name        = COALESCE(sqlc.narg(name)::TEXT, projects_groups.name),
    slug        = COALESCE(sqlc.narg(slug)::TEXT, projects_groups.slug),
    description = COALESCE(sqlc.narg(description)::TEXT, projects_groups.description),
    lucide_icon = COALESCE(sqlc.narg(lucide_icon)::TEXT, projects_groups.lucide_icon),
    private     = COALESCE(sqlc.narg(private)::BOOLEAN, projects_groups.private),
    updated_at  = NOW()
WHERE id = sqlc.arg(id)::UUID
RETURNING *;

-- name: DeleteProjectGroup :execrows
DELETE FROM projects_groups WHERE id = sqlc.arg(id)::UUID;

-- name: SelectProjectGroup :one
--
-- A group with its counts and @caller's role in it (admin, member or
-- none). `projects_count` counts the projects of the
-- group @caller sees: the public ones, those @caller is a member of, and
-- all of them when @caller_is_ws_admin.
--
SELECT
    sqlc.embed(g),
    (SELECT COUNT(1) FROM projects_groups_members m WHERE m."group" = g.id) AS members_count,
    (SELECT COUNT(1) FROM projects_groups_members m WHERE m."group" = g.id AND m.is_admin) AS admins_count,
    (SELECT COUNT(1) FROM projects p
     WHERE p.project_group = g.id
       AND (
         p.private IS FALSE
         OR sqlc.arg(caller_is_ws_admin)::BOOLEAN
         OR EXISTS (SELECT 1 FROM projects_members up WHERE up.project = p.id AND up."user" = sqlc.arg(caller)::UUID)
       )) AS projects_count,
    COALESCE(
      (SELECT CASE WHEN m.is_admin THEN 'admin' ELSE 'member' END
       FROM projects_groups_members m WHERE m."group" = g.id AND m."user" = sqlc.arg(caller)::UUID),
      'none'
    )::TEXT AS caller_role
FROM projects_groups g
WHERE g.id = sqlc.arg(id)::UUID;

-- name: SelectProjectGroups :many
--
-- The groups of @workspace that @caller sees: open groups, private ones
-- @caller is a member of, and all of them when @caller_is_ws_admin.
-- Counts and role as SelectProjectGroup.
--
SELECT
    sqlc.embed(g),
    (SELECT COUNT(1) FROM projects_groups_members m WHERE m."group" = g.id) AS members_count,
    (SELECT COUNT(1) FROM projects_groups_members m WHERE m."group" = g.id AND m.is_admin) AS admins_count,
    (SELECT COUNT(1) FROM projects p
     WHERE p.project_group = g.id
       AND (
         p.private IS FALSE
         OR sqlc.arg(caller_is_ws_admin)::BOOLEAN
         OR EXISTS (SELECT 1 FROM projects_members up WHERE up.project = p.id AND up."user" = sqlc.arg(caller)::UUID)
       )) AS projects_count,
    COALESCE(
      (SELECT CASE WHEN m.is_admin THEN 'admin' ELSE 'member' END
       FROM projects_groups_members m WHERE m."group" = g.id AND m."user" = sqlc.arg(caller)::UUID),
      'none'
    )::TEXT AS caller_role,
    COUNT(1) OVER() AS full_count
FROM projects_groups g
WHERE g.workspace = sqlc.arg(workspace)::UUID
  AND (
    g.private IS FALSE
    OR sqlc.arg(caller_is_ws_admin)::BOOLEAN
    OR EXISTS (
      SELECT 1 FROM projects_groups_members m
      WHERE m."group" = g.id AND m."user" = sqlc.arg(caller)::UUID
    )
  )
ORDER BY LOWER(g.name) ASC, g.id ASC
LIMIT sqlc.arg(lim)::INTEGER OFFSET sqlc.arg(off)::INTEGER;

-- name: SelectProjectGroupIDBySlug :one
SELECT id FROM projects_groups
WHERE workspace = sqlc.arg(workspace)::UUID AND slug = sqlc.arg(slug)::TEXT;

-- name: SelectProjectGroupSlugsLike :many
--
-- Slugs of the workspace's groups that are @base or @base followed by a
-- -suffix, to pick a free one (base, base-2, ...). Slugs only hold
-- [a-z0-9-], so LIKE needs no escaping.
--
SELECT slug FROM projects_groups
WHERE workspace = sqlc.arg(workspace)::UUID
  AND (slug = sqlc.arg(base)::TEXT OR slug LIKE sqlc.arg(base)::TEXT || '-%');

-- name: SelectProjectGroupMember :one
SELECT * FROM projects_groups_members
WHERE "group" = sqlc.arg(group_id)::UUID AND "user" = sqlc.arg(user_id)::UUID;

-- name: InsertProjectGroupMember :execrows
--
-- Adds a member; 0 rows when they already are one.
--
INSERT INTO projects_groups_members ("group", "user", is_admin)
VALUES (sqlc.arg(group_id)::UUID, sqlc.arg(user_id)::UUID, sqlc.arg(is_admin)::BOOLEAN)
ON CONFLICT ("group", "user") DO NOTHING;

-- name: DeleteProjectGroupMember :execrows
--
-- Removes a member; 0 rows when they were not one.
--
DELETE FROM projects_groups_members
WHERE "group" = sqlc.arg(group_id)::UUID AND "user" = sqlc.arg(user_id)::UUID;

-- name: UpdateProjectGroupMemberAdmin :execrows
--
-- Sets a member's admin flag; 0 rows when they are not a member or the
-- flag is already set so.
--
UPDATE projects_groups_members SET is_admin = sqlc.arg(is_admin)::BOOLEAN
WHERE "group" = sqlc.arg(group_id)::UUID
  AND "user" = sqlc.arg(user_id)::UUID
  AND is_admin IS DISTINCT FROM sqlc.arg(is_admin)::BOOLEAN;

-- name: SelectProjectGroupMemberIDs :many
SELECT "user" FROM projects_groups_members WHERE "group" = sqlc.arg(group_id)::UUID;

-- name: SearchProjectGroupMembers :many
--
-- The members of a group, as SearchProjectMembers for a project: names
-- of the workspace only, members removed from the workspace left out,
-- admins first unless @rank_patterns ranks a text search.
--
SELECT
    sqlc.embed(u),
    gm.is_admin,
    gm.added_on,
    -- Where the rights come from, in the shape of SearchProjectMembers.
    FALSE::BOOLEAN AS direct,
    FALSE::BOOLEAN AS direct_admin,
    TRUE::BOOLEAN AS group_member,
    gm.is_admin AS group_admin,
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
JOIN projects_groups_members gm ON gm."user" = u.id AND gm."group" = sqlc.arg(group_id)::UUID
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
    AND (sqlc.narg('email')::TEXT IS NULL OR u.email = sqlc.narg('email')::TEXT)
    AND (COALESCE(sqlc.narg('admin')::BOOL, FALSE) IS FALSE OR gm.is_admin IS TRUE)
    AND (
        COALESCE(cardinality(sqlc.narg('user_ids')::UUID[]), 0) = 0
        OR u.id = ANY(sqlc.narg('user_ids')::UUID[])
    )
ORDER BY
    CASE WHEN sqlc.narg('rank_patterns')::TEXT[] IS NULL THEN 0
         WHEN search_words_start(ARRAY[unw.first_name, unw.last_name, u.email, unw.nickname],
                                 sqlc.narg('rank_patterns')::TEXT[]) THEN 0
         ELSE 1 END ASC,
    CASE WHEN sqlc.narg('rank_patterns')::TEXT[] IS NULL AND gm.is_admin THEN 0 ELSE 1 END ASC,
    unw.last_name  ASC NULLS LAST,
    unw.first_name ASC NULLS LAST,
    u.email ASC
LIMIT sqlc.arg(lim)::INTEGER OFFSET sqlc.arg(off)::INTEGER;

-- name: SelectProjectGroupLiveScope :one
--
-- What decides who receives a group's live events, read in the
-- transaction of the change.
--
SELECT workspace, private FROM projects_groups WHERE id = sqlc.arg(id)::UUID;

-- name: SelectPrivateProjectGroupAudience :many
--
-- Who may see a private group live: its members and the workspace's
-- admins.
--
SELECT gm."user" FROM projects_groups_members gm WHERE gm."group" = sqlc.arg(group_id)::UUID
UNION
SELECT uw."user" FROM users_workspaces uw
WHERE uw.workspace = sqlc.arg(workspace)::UUID AND uw.is_admin AND uw.active;

-- name: SelectProjectGroupRefs :many
--
-- The groups of @ids as projects name them, with whether @caller is one of
-- their members (to tell whether they see a private one).
--
SELECT
    g.id, g.name, g.slug, g.lucide_icon, g.private,
    EXISTS (
      SELECT 1 FROM projects_groups_members m
      WHERE m."group" = g.id AND m."user" = sqlc.arg(caller)::UUID
    )::BOOLEAN AS caller_member
FROM projects_groups g
WHERE g.id = ANY(sqlc.arg(ids)::UUID[]);

-- name: SelectProjectGroupProjectIDs :many
SELECT id FROM projects WHERE project_group = sqlc.arg(group_id)::UUID ORDER BY id;

-- name: SelectVisibleProjectGroupProjects :many
--
-- The projects of a group a reader (@caller) sees, archived ones
-- included: every one for a workspace admin, else the public ones and
-- those they are a member of (through the group included).
--
SELECT p.id, (p.archived_at IS NOT NULL)::BOOLEAN AS archived
FROM projects p
WHERE p.project_group = sqlc.arg(group_id)::UUID
  AND (
    sqlc.arg(caller_is_ws_admin)::BOOLEAN
    OR NOT p.private
    OR EXISTS (SELECT 1 FROM projects_members m WHERE m.project = p.id AND m."user" = sqlc.arg(caller)::UUID)
  )
ORDER BY p.id;

-- name: SelectProjectGroupInheritedAccess :many
--
-- The (member, project) pairs the group alone gives: its members, or only
-- @user_id when set, on its projects they are not a direct member of.
-- Read while the membership exists (after adding it, before removing it).
--
SELECT gm."user", p.id AS project
FROM projects_groups_members gm
JOIN projects p ON p.project_group = gm."group"
WHERE gm."group" = sqlc.arg(group_id)::UUID
  AND (sqlc.narg(user_id)::UUID IS NULL OR gm."user" = sqlc.narg(user_id)::UUID)
  AND NOT EXISTS (
    SELECT 1 FROM users_projects up WHERE up.project = p.id AND up."user" = gm."user"
  )
ORDER BY gm."user", p.id;

-- name: LockProjectForMove :one
--
-- Locks a project row for its move to another group (taken before the
-- groups' rows, see LockProjectGroups), and reads what the move checks.
--
SELECT id, workspace, project_group, archived_at, statuses_from_group FROM projects WHERE id = sqlc.arg(id)::UUID FOR UPDATE;

-- name: LockProjectGroups :many
--
-- Locks the rows of the groups of a move (its source and its target), in
-- id order against deadlocks with a concurrent move. Groups of another
-- workspace are left out.
--
SELECT id, name FROM projects_groups
WHERE id = ANY(sqlc.arg(ids)::UUID[]) AND workspace = sqlc.arg(workspace)::UUID
ORDER BY id
FOR UPDATE;

-- name: SelectProjectRightsInGroup :many
--
-- The members and admins @project has in group @group_id (none when
-- NULL): its own and the group's, as projects_members would give them.
-- Read for the current group and the target one of a move.
--
SELECT m."user", BOOL_OR(m.is_admin)::BOOLEAN AS is_admin
FROM (
    SELECT up."user", up.is_admin FROM users_projects up WHERE up.project = sqlc.arg(project)::UUID
    UNION ALL
    SELECT gm."user", gm.is_admin FROM projects_groups_members gm WHERE gm."group" = sqlc.narg(group_id)::UUID
) m
GROUP BY m."user"
ORDER BY m."user";

-- name: SetProjectGroupOfProject :exec
--
-- Moves a project to a group, whose statuses it then inherits, or out of
-- any (its statuses then its own).
--
UPDATE projects SET
    project_group       = sqlc.narg(group_id)::UUID,
    statuses_from_group = sqlc.narg(group_id)::UUID IS NOT NULL,
    updated_at          = NOW()
WHERE id = sqlc.arg(id)::UUID;

-- name: SelectProjectStatusesScope :one
--
-- Where a project's statuses come from: its group, and whether it
-- inherits the group's statuses.
--
SELECT project_group, statuses_from_group FROM projects WHERE id = sqlc.arg(id)::UUID;

-- name: SetProjectStatusesFromGroup :exec
--
-- Switches a project's inheritance of its group's statuses.
--
UPDATE projects SET statuses_from_group = sqlc.arg(inherit)::BOOLEAN, updated_at = NOW()
WHERE id = sqlc.arg(id)::UUID;

-- name: SelectGroupInheritingProjects :many
--
-- The projects of a group, archived ones included, that inherit its
-- statuses.
--
SELECT id FROM projects
WHERE project_group = sqlc.arg(project_group)::UUID AND statuses_from_group
ORDER BY id;

-- name: SelectWorkspaceMembersAsProjectMembers :many
--
-- Members of @workspace among @user_ids in the shape of
-- SearchProjectGroupMembers (no rights: is_admin and their sources
-- false), to name the members a move changes.
--
SELECT
    sqlc.embed(u),
    FALSE::BOOLEAN AS is_admin,
    uw.added_on,
    FALSE::BOOLEAN AS direct,
    FALSE::BOOLEAN AS direct_admin,
    FALSE::BOOLEAN AS group_member,
    FALSE::BOOLEAN AS group_admin,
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
JOIN users_workspaces uw ON uw."user" = u.id AND uw.workspace = sqlc.arg(workspace)::UUID
LEFT JOIN users_names unw ON unw."user" = u.id AND unw.workspace = sqlc.arg(workspace)::UUID
WHERE u.id = ANY(sqlc.arg(user_ids)::UUID[])
ORDER BY unw.last_name ASC NULLS LAST, unw.first_name ASC NULLS LAST, u.email ASC;
