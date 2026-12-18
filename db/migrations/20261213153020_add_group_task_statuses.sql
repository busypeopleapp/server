-- +goose Up
-- +goose StatementBegin
-- A project group defines task statuses and their logic, as a project
-- does: a status is a project's or a group's, never both. The projects of
-- a group inherit its statuses while `statuses_from_group` is set; then
-- they have none of their own. See internal/pkg/projects/README.md.
ALTER TABLE tasks_statuses ALTER COLUMN project DROP NOT NULL;

ALTER TABLE tasks_statuses ADD COLUMN project_group UUID NULL;

ALTER TABLE tasks_statuses
    ADD CONSTRAINT tasks_statuses_project_group_fk
        FOREIGN KEY (project_group) REFERENCES projects_groups(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE tasks_statuses
    ADD CONSTRAINT tasks_statuses_scope_check CHECK (NUM_NONNULLS(project, project_group) = 1);

-- Names are unique within a group too.
CREATE UNIQUE INDEX IF NOT EXISTS tasks_statuses_project_group_name_unique
    ON tasks_statuses(project_group, name) WHERE project_group IS NOT NULL;

CREATE INDEX IF NOT EXISTS tasks_statuses_project_group_index
    ON tasks_statuses(project_group, id ASC) WHERE project_group IS NOT NULL;

-- Whether the project uses its group's statuses; never without a group.
ALTER TABLE projects ADD COLUMN statuses_from_group BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE projects
    ADD CONSTRAINT projects_statuses_from_group_check CHECK (NOT statuses_from_group OR project_group IS NOT NULL);

-- The statuses a status change left and reached, with their names at the
-- time (NULL for todo): no foreign key, the activity outlives them.
ALTER TABLE projects_activities ADD COLUMN status_from UUID NULL;

ALTER TABLE projects_activities ADD COLUMN status_from_name TEXT NULL;

ALTER TABLE projects_activities ADD COLUMN status_to UUID NULL;

ALTER TABLE projects_activities ADD COLUMN status_to_name TEXT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE projects_activities DROP COLUMN IF EXISTS status_to_name;

ALTER TABLE projects_activities DROP COLUMN IF EXISTS status_to;

ALTER TABLE projects_activities DROP COLUMN IF EXISTS status_from_name;

ALTER TABLE projects_activities DROP COLUMN IF EXISTS status_from;

ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_statuses_from_group_check;

ALTER TABLE projects DROP COLUMN IF EXISTS statuses_from_group;

-- Group statuses have no project to go back to: their tasks go back to
-- todo.
UPDATE tasks SET status = NULL
WHERE status IN (SELECT id FROM tasks_statuses WHERE project_group IS NOT NULL);

DELETE FROM tasks_statuses WHERE project_group IS NOT NULL;

DROP INDEX IF EXISTS tasks_statuses_project_group_index;

DROP INDEX IF EXISTS tasks_statuses_project_group_name_unique;

ALTER TABLE tasks_statuses DROP CONSTRAINT IF EXISTS tasks_statuses_scope_check;

ALTER TABLE tasks_statuses DROP CONSTRAINT IF EXISTS tasks_statuses_project_group_fk;

ALTER TABLE tasks_statuses DROP COLUMN IF EXISTS project_group;

ALTER TABLE tasks_statuses ALTER COLUMN project SET NOT NULL;
-- +goose StatementEnd
