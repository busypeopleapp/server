-- +goose Up
-- +goose StatementBegin

-- Manual ordering of tasks. `position` is a dense, 0-based index inside
-- the task's ordering group:
--
--   - a top-level task is ordered within its (project, status) column,
--     a NULL status being the implicit "todo" column;
--   - a sub-task is ordered among its siblings (same parent_task),
--     whatever their status.
--
-- There is no uniqueness constraint: a deferrable one cannot be partial,
-- and the two grouping rules do not fit a single constraint. Every write
-- that moves positions locks the project row first, which serializes
-- them per project.
ALTER TABLE tasks ADD COLUMN position INTEGER NOT NULL DEFAULT 0;

-- Backfill: number each group newest first, so existing data follows the
-- same rule as new tasks (a created task goes on top of its group).
UPDATE tasks t
SET position = ordered.rn - 1
FROM (
    SELECT id,
           ROW_NUMBER() OVER (
               PARTITION BY project,
                            parent_task,
                            CASE WHEN parent_task IS NULL THEN status END
               ORDER BY id DESC
           ) AS rn
    FROM tasks
) AS ordered
WHERE t.id = ordered.id;

-- Writers always set the position explicitly.
ALTER TABLE tasks ALTER COLUMN position DROP DEFAULT;

-- Reading a group in order: a project column (parent_task IS NULL plus a
-- status) or the sub-tasks of a parent.
CREATE INDEX IF NOT EXISTS tasks_position_index ON tasks(project, parent_task, status, position);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS tasks_position_index;
ALTER TABLE tasks DROP COLUMN IF EXISTS position;
-- +goose StatementEnd
