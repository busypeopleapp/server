--
-- Milestones of a project (`projects_milestones`). See the create
-- migration for the column semantics.
--

-- name: InsertProjectMilestone :one
INSERT INTO projects_milestones (project, name, due_date, description_document)
VALUES (
    sqlc.arg(project)::UUID,
    sqlc.arg(name)::TEXT,
    sqlc.narg(due_date)::TIMESTAMPTZ,
    sqlc.narg(description_document)::UUID
)
RETURNING *;

-- name: SelectProjectMilestoneByID :one
SELECT * FROM projects_milestones WHERE id = $1;

-- name: SelectProjectMilestoneByDescriptionDocument :one
--
-- Reverse lookup from `description_document`, used by the documents
-- domain to log description edits on the milestone.
--
SELECT * FROM projects_milestones WHERE description_document = $1;

-- name: SelectProjectMilestoneWithTasksCount :one
--
-- A milestone with the number of tasks linked to it (any state). The
-- count uses the partial `tasks_milestone_index`.
--
SELECT
    sqlc.embed(m),
    (SELECT COUNT(1) FROM tasks t WHERE t.milestone = m.id) AS tasks_count
FROM projects_milestones m
WHERE m.id = $1;

-- name: SelectProjectMilestones :many
--
-- Milestones of a project with their linked tasks count: open ones
-- first, then by due date (none last), then by name.
--
SELECT
    sqlc.embed(m),
    (SELECT COUNT(1) FROM tasks t WHERE t.milestone = m.id) AS tasks_count
FROM projects_milestones m
WHERE m.project = $1
ORDER BY m.completed_at IS NOT NULL, m.due_date ASC NULLS LAST, LOWER(m.name), m.id;

-- name: UpdateProjectMilestone :one
--
-- Partial update: a NULL argument means "no change". @clear_due_date
-- removes the due date and wins over @due_date.
--
UPDATE projects_milestones SET
    name                 = COALESCE(sqlc.narg(name)::TEXT, name),
    due_date             = CASE WHEN sqlc.arg(clear_due_date)::BOOLEAN THEN NULL
                                ELSE COALESCE(sqlc.narg(due_date)::TIMESTAMPTZ, due_date) END,
    description_document = COALESCE(sqlc.narg(description_document)::UUID, description_document),
    updated_at           = NOW()
WHERE id = sqlc.arg(id)::UUID
RETURNING *;

-- name: SetProjectMilestoneCompleted :one
--
-- TRUE marks the milestone completed (completed_at = NOW()), FALSE
-- reopens it.
--
UPDATE projects_milestones SET
    completed_at = CASE WHEN sqlc.arg(completed)::BOOLEAN THEN NOW() ELSE NULL END,
    updated_at   = NOW()
WHERE id = sqlc.arg(id)::UUID
RETURNING *;

-- name: DeleteProjectMilestone :one
--
-- Deletes a milestone. Its tasks are unlinked by the FK (SET NULL); the
-- caller removes it from boards and deletes its description document.
--
DELETE FROM projects_milestones WHERE id = $1 RETURNING *;

-- name: RemoveMilestoneFromProjectBoards :exec
--
-- A milestone is deleted: drop it from every board of its project.
--
UPDATE projects_boards
SET milestones = array_remove(milestones, sqlc.arg(milestone)::UUID), updated_at = NOW()
WHERE project = sqlc.arg(project)::UUID
  AND sqlc.arg(milestone)::UUID = ANY(milestones);

-- name: CountProjectMilestonesAmong :one
--
-- How many of @ids are milestones of the project. Used to validate a
-- board's milestone filter.
--
SELECT COUNT(1) FROM projects_milestones
WHERE project = sqlc.arg(project)::UUID AND id = ANY(sqlc.arg(ids)::UUID[]);

-- name: DeleteMilestoneDescriptionDocument :exec
--
-- Deletes the internal document holding a deleted milestone's
-- description (its versions cascade; blocks are swept by the cleaner).
--
DELETE FROM documents WHERE id = $1;
