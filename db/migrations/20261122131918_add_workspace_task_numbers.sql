-- +goose Up
-- +goose StatementBegin

-- Human-friendly task numbers ("#123"), unique within a workspace and
-- assigned in creation order. The UUID stays the task's identifier; the
-- number is for people to share and type.
--
-- `tasks.workspace` denormalizes the project's workspace (projects never
-- move between workspaces) so the uniqueness can be a plain constraint.
ALTER TABLE tasks ADD COLUMN workspace UUID NULL;
ALTER TABLE tasks ADD COLUMN number BIGINT NULL;

UPDATE tasks t SET workspace = p.workspace FROM projects p WHERE p.id = t.project;

-- Backfill: number existing tasks per workspace in creation order.
UPDATE tasks t
SET number = numbered.rn
FROM (
    SELECT id, ROW_NUMBER() OVER (PARTITION BY workspace ORDER BY id) AS rn
    FROM tasks
) AS numbered
WHERE t.id = numbered.id;

ALTER TABLE tasks ALTER COLUMN workspace SET NOT NULL;
ALTER TABLE tasks ALTER COLUMN number SET NOT NULL;

ALTER TABLE tasks
    ADD CONSTRAINT tasks_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE tasks ADD CONSTRAINT tasks_workspace_number_unique UNIQUE (workspace, number);

-- Next number to hand out in each workspace, in its own table so
-- workspace reads don't carry it. ClaimTaskNumber upserts the row in the
-- task insert transaction: the row lock serializes concurrent creations,
-- and numbers of deleted tasks are not reused.
CREATE TABLE IF NOT EXISTS workspaces_task_counters
(
    workspace   UUID    NOT NULL,
    next_number BIGINT  NOT NULL
);

ALTER TABLE workspaces_task_counters ADD CONSTRAINT workspaces_task_counters_pk PRIMARY KEY (workspace);

ALTER TABLE workspaces_task_counters
    ADD CONSTRAINT workspaces_task_counters_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

INSERT INTO workspaces_task_counters (workspace, next_number)
SELECT workspace, MAX(number) + 1 FROM tasks GROUP BY workspace;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS workspaces_task_counters;
ALTER TABLE tasks DROP CONSTRAINT IF EXISTS tasks_workspace_number_unique;
ALTER TABLE tasks DROP CONSTRAINT IF EXISTS tasks_workspace_fk;
ALTER TABLE tasks DROP COLUMN IF EXISTS number;
ALTER TABLE tasks DROP COLUMN IF EXISTS workspace;
-- +goose StatementEnd
