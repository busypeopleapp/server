--
-- Custom kanban boards of a project (`projects_boards`). See the
-- create migration for the column semantics.
--

-- name: InsertProjectBoard :one
INSERT INTO projects_boards
(
    project,
    owner,
    name,
    shared,
    statuses,
    assignees,
    include_archived,
    include_completed,
    include_todo,
    slug,
    milestones,
    sprints,
    current_sprint,
    labels
)
VALUES (
    sqlc.arg(project)::UUID,
    sqlc.arg(owner)::UUID,
    sqlc.arg(name)::TEXT,
    sqlc.arg(shared)::BOOLEAN,
    sqlc.arg(statuses)::UUID[],
    sqlc.arg(assignees)::UUID[],
    sqlc.arg(include_archived)::BOOLEAN,
    sqlc.arg(include_completed)::BOOLEAN,
    sqlc.arg(include_todo)::BOOLEAN,
    sqlc.arg(slug)::TEXT,
    sqlc.arg(milestones)::UUID[],
    sqlc.arg(sprints)::INTEGER[],
    sqlc.arg(current_sprint)::BOOLEAN,
    sqlc.narg(labels)::JSONB
)
RETURNING *;

-- name: SelectProjectBoardByID :one
SELECT * FROM projects_boards WHERE id = $1;

-- name: SelectProjectBoards :many
--
-- Boards of a project visible in @viewer's list: the ones they own plus
-- every shared board. Sorted by name (case-insensitive), id as the
-- stable tiebreaker.
--
SELECT b.*, COUNT(1) OVER() AS full_count
FROM projects_boards b
WHERE b.project = sqlc.arg(project)::UUID
  AND (b.owner = sqlc.arg(viewer)::UUID OR b.shared)
ORDER BY LOWER(b.name), b.id
LIMIT sqlc.arg(lim)::INT OFFSET sqlc.arg(off)::INT;

-- name: UpdateProjectBoard :one
--
-- Partial update: a NULL argument means "no change". For the two lists,
-- an empty array clears them (no status selection / no assignee filter).
-- @labels is set (NULL clearing it) only when @set_labels is TRUE.
--
UPDATE projects_boards SET
    name              = COALESCE(sqlc.narg(name)::TEXT,                 name),
    shared            = COALESCE(sqlc.narg(shared)::BOOLEAN,            shared),
    statuses          = COALESCE(sqlc.narg(statuses)::UUID[],           statuses),
    assignees         = COALESCE(sqlc.narg(assignees)::UUID[],          assignees),
    include_archived  = COALESCE(sqlc.narg(include_archived)::BOOLEAN,  include_archived),
    include_completed = COALESCE(sqlc.narg(include_completed)::BOOLEAN, include_completed),
    include_todo      = COALESCE(sqlc.narg(include_todo)::BOOLEAN,      include_todo),
    slug              = COALESCE(sqlc.narg(slug)::TEXT,                 slug),
    milestones        = COALESCE(sqlc.narg(milestones)::UUID[],         milestones),
    sprints           = COALESCE(sqlc.narg(sprints)::INTEGER[],         sprints),
    current_sprint    = COALESCE(sqlc.narg(current_sprint)::BOOLEAN,    current_sprint),
    labels            = CASE WHEN sqlc.arg(set_labels)::BOOLEAN THEN sqlc.narg(labels)::JSONB ELSE labels END,
    updated_at        = NOW()
WHERE id = sqlc.arg(id)::UUID
RETURNING *;

-- name: DeleteProjectBoard :execrows
DELETE FROM projects_boards WHERE id = $1;

-- name: DeleteMemberPrivateProjectBoards :exec
--
-- A member left the project: their private boards go with them.
--
DELETE FROM projects_boards
WHERE project = sqlc.arg(project)::UUID
  AND owner = sqlc.arg(owner)::UUID
  AND NOT shared;

-- name: OrphanMemberSharedProjectBoards :exec
--
-- A member left the project: their shared boards stay, without an
-- owner, and become managed by project / workspace admins.
--
UPDATE projects_boards
SET owner = NULL, updated_at = NOW()
WHERE project = sqlc.arg(project)::UUID
  AND owner = sqlc.arg(owner)::UUID
  AND shared;

-- name: RemoveStatusFromProjectBoards :exec
--
-- A status is deleted: drop it from every board of its project.
--
UPDATE projects_boards
SET statuses = array_remove(statuses, sqlc.arg(status)::UUID), updated_at = NOW()
WHERE project = sqlc.arg(project)::UUID
  AND sqlc.arg(status)::UUID = ANY(statuses);

-- name: RemapProjectBoardStatuses :exec
--
-- Rewrites the status columns of the project's boards: each status of
-- @old becomes the one at the same index in @new (its copy), in place.
--
UPDATE projects_boards b SET
    statuses = ARRAY(
        SELECT COALESCE(
            (SELECT m.new_status FROM (
                SELECT UNNEST(sqlc.arg(old)::UUID[]) AS old_status, UNNEST(sqlc.arg(new)::UUID[]) AS new_status
            ) m WHERE m.old_status = c.id),
            c.id
        )
        FROM UNNEST(b.statuses) WITH ORDINALITY AS c(id, ord)
        ORDER BY c.ord
    ),
    updated_at = NOW()
WHERE b.project = sqlc.arg(project)::UUID AND b.statuses && sqlc.arg(old)::UUID[];

-- name: ResetProjectBoardStatuses :many
--
-- Resets to every status the boards of the project whose columns name
-- statuses (its statuses are changing set); returns them, by name.
--
UPDATE projects_boards SET statuses = '{}', updated_at = NOW()
WHERE project = sqlc.arg(project)::UUID AND CARDINALITY(statuses) > 0
RETURNING id, name;

-- name: CountProjectBoardsWithStatuses :many
--
-- The boards of the project whose columns name statuses: those a change
-- of its statuses' set would reset.
--
SELECT id, name FROM projects_boards
WHERE project = sqlc.arg(project)::UUID AND CARDINALITY(statuses) > 0
ORDER BY name, id;

-- name: CountProjectMembersAmong :one
--
-- How many of @users are members of the project. Used to validate a
-- board's assignee filter.
--
SELECT COUNT(DISTINCT "user")
FROM projects_members
WHERE project = sqlc.arg(project)::UUID
  AND "user" = ANY(sqlc.arg(users)::UUID[]);

-- name: SelectProjectBoardSlugsLike :many
--
-- Slugs of the project's boards that are @base or @base followed by a
-- -suffix. Used to pick a free slug on creation (base, base-2, ...).
-- Slugs only hold [a-z0-9-], so LIKE needs no escaping.
--
SELECT slug
FROM projects_boards
WHERE project = sqlc.arg(project)::UUID
  AND (slug = sqlc.arg(base)::TEXT OR slug LIKE sqlc.arg(base)::TEXT || '-%');

-- name: SelectProjectBoardBySlug :one
SELECT * FROM projects_boards
WHERE project = sqlc.arg(project)::UUID AND slug = sqlc.arg(slug)::TEXT;

-- name: SelectProjectBoardsLabels :many
--
-- The boards of a project with a label filter, to drop a deleted label
-- category or value from them.
--
SELECT id, labels FROM projects_boards
WHERE project = sqlc.arg(project)::UUID AND labels IS NOT NULL
ORDER BY id;

-- name: UpdateProjectBoardLabels :exec
UPDATE projects_boards SET labels = sqlc.narg(labels)::JSONB, updated_at = NOW()
WHERE id = sqlc.arg(id)::UUID;
