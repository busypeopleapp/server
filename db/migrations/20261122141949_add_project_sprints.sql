-- +goose Up
-- +goose StatementBegin

-- Sprints of a project. They are not stored: sprint n runs from
-- sprint_begin_date + (n - 1) * sprint_length_days for
-- sprint_length_days days, and is closed when n < current_sprint. Only
-- the settings and the current sprint number are kept. Turning sprints
-- off hides them without deleting anything.
--
-- sprint_start_day is the ISO day of the week sprints start on
-- (1 = Monday ... 7 = Sunday); sprint_begin_date must fall on it. The
-- three settings are required while sprints are enabled (app code).
ALTER TABLE projects ADD COLUMN sprints_enabled    BOOLEAN  NOT NULL DEFAULT FALSE;
ALTER TABLE projects ADD COLUMN sprint_start_day   SMALLINT NULL;
ALTER TABLE projects ADD COLUMN sprint_length_days INTEGER  NULL;
ALTER TABLE projects ADD COLUMN sprint_begin_date  DATE     NULL;
ALTER TABLE projects ADD COLUMN current_sprint     INTEGER  NOT NULL DEFAULT 1;

ALTER TABLE projects ADD CONSTRAINT projects_sprint_start_day_check
    CHECK (sprint_start_day IS NULL OR sprint_start_day BETWEEN 1 AND 7);
ALTER TABLE projects ADD CONSTRAINT projects_sprint_length_days_check
    CHECK (sprint_length_days IS NULL OR sprint_length_days BETWEEN 1 AND 365);
ALTER TABLE projects ADD CONSTRAINT projects_current_sprint_check CHECK (current_sprint >= 1);

-- The sprint (number) a top-level task is planned in. Closing a sprint
-- moves its open tasks to the next one.
ALTER TABLE tasks ADD COLUMN sprint INTEGER NULL;
CREATE INDEX IF NOT EXISTS tasks_project_sprint_index ON tasks(project, sprint) WHERE sprint IS NOT NULL;

-- Boards can show tasks of these sprints, and/or of the current sprint
-- (followed as sprints get closed).
ALTER TABLE projects_boards ADD COLUMN sprints        INTEGER[] NOT NULL DEFAULT '{}';
ALTER TABLE projects_boards ADD COLUMN current_sprint BOOLEAN   NOT NULL DEFAULT FALSE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE projects_boards DROP COLUMN IF EXISTS current_sprint;
ALTER TABLE projects_boards DROP COLUMN IF EXISTS sprints;
DROP INDEX IF EXISTS tasks_project_sprint_index;
ALTER TABLE tasks DROP COLUMN IF EXISTS sprint;
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_current_sprint_check;
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_sprint_length_days_check;
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_sprint_start_day_check;
ALTER TABLE projects DROP COLUMN IF EXISTS current_sprint;
ALTER TABLE projects DROP COLUMN IF EXISTS sprint_begin_date;
ALTER TABLE projects DROP COLUMN IF EXISTS sprint_length_days;
ALTER TABLE projects DROP COLUMN IF EXISTS sprint_start_day;
ALTER TABLE projects DROP COLUMN IF EXISTS sprints_enabled;
-- +goose StatementEnd
