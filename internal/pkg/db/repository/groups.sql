-- name: InsertGroup :one
INSERT INTO workspaces_groups (workspace, name, description, created_by)
VALUES ($1, $2, sqlc.narg(description)::TEXT, sqlc.narg(created_by)::UUID)
RETURNING *;

-- name: SelectGroup :one
--
-- A group of a workspace, with how many of its members are active
-- members of the workspace.
--
SELECT sqlc.embed(g), (
    SELECT COUNT(1) FROM workspaces_groups_members gm
    JOIN users_workspaces uw ON uw."user" = gm."user" AND uw.workspace = g.workspace AND uw.active IS TRUE
    WHERE gm."group" = g.id
) AS members_count
FROM workspaces_groups g
WHERE g.id = $1 AND g.workspace = $2;

-- name: SelectGroups :many
--
-- Groups of a workspace by name, with their active members count.
--   @text: partial, case-insensitive match on the name (NULL: all).
--   @ids:  only these groups (NULL or empty: all).
--
SELECT sqlc.embed(g), (
    SELECT COUNT(1) FROM workspaces_groups_members gm
    JOIN users_workspaces uw ON uw."user" = gm."user" AND uw.workspace = g.workspace AND uw.active IS TRUE
    WHERE gm."group" = g.id
) AS members_count, COUNT(1) OVER() AS full_count
FROM workspaces_groups g
WHERE g.workspace = $1
  AND (sqlc.narg('text')::TEXT IS NULL OR g.name ILIKE ('%' || sqlc.narg('text')::TEXT || '%'))
  AND (COALESCE(cardinality(sqlc.narg('ids')::UUID[]), 0) = 0 OR g.id = ANY(sqlc.narg('ids')::UUID[]))
ORDER BY LOWER(g.name) ASC, g.id ASC
LIMIT $2 OFFSET $3;

-- name: UpdateGroup :one
UPDATE workspaces_groups SET
    name        = COALESCE(sqlc.narg('name')::TEXT, name),
    description = CASE WHEN sqlc.arg('clear_description')::BOOLEAN THEN NULL
                       ELSE COALESCE(sqlc.narg('description')::TEXT, description) END,
    updated_at  = NOW()
WHERE id = $1 AND workspace = $2
RETURNING *;

-- name: DeleteGroup :execrows
DELETE FROM workspaces_groups WHERE id = $1 AND workspace = $2;

-- name: InsertGroupMembers :execrows
--
-- Adds users to a group; those already in it are skipped.
--
INSERT INTO workspaces_groups_members ("group", "user")
SELECT $1, u FROM UNNEST(sqlc.arg(users)::UUID[]) AS u
ON CONFLICT DO NOTHING;

-- name: DeleteGroupMember :execrows
DELETE FROM workspaces_groups_members WHERE "group" = $1 AND "user" = $2;

-- name: SelectGroupMembers :many
--
-- The active workspace members of a group, oldest first.
--
SELECT gm."user", gm.added_on, COUNT(1) OVER() AS full_count
FROM workspaces_groups_members gm
JOIN workspaces_groups g ON g.id = gm."group"
JOIN users_workspaces uw ON uw."user" = gm."user" AND uw.workspace = g.workspace AND uw.active IS TRUE
WHERE gm."group" = $1
ORDER BY gm.added_on ASC, gm."user" ASC
LIMIT $2 OFFSET $3;

-- name: SelectUserGroupIDs :many
--
-- The groups of a workspace a user belongs to, to resolve their access.
--
SELECT g.id
FROM workspaces_groups_members gm
JOIN workspaces_groups g ON g.id = gm."group"
WHERE gm."user" = $1 AND g.workspace = $2;
