-- +goose Up
-- +goose StatementBegin

-- Whether the project uses milestones. Turning it off hides milestones
-- (the API behaves as if they didn't exist) without deleting anything:
-- milestones, task links and board filters come back when it is turned
-- on again.
ALTER TABLE projects ADD COLUMN milestones_enabled BOOLEAN NOT NULL DEFAULT FALSE;

-- Milestones of a project. `description_document` references an internal
-- document, like a task description; deleting the milestone deletes it.
CREATE TABLE IF NOT EXISTS projects_milestones
(
    id                   UUID         NOT NULL DEFAULT uuidv7(),
    project              UUID         NOT NULL,
    name                 TEXT         NOT NULL,
    due_date             TIMESTAMPTZ  NULL,
    description_document UUID         NULL,
    completed_at         TIMESTAMPTZ  NULL,
    created_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

ALTER TABLE projects_milestones ADD CONSTRAINT projects_milestones_pk PRIMARY KEY (id);

ALTER TABLE projects_milestones
    ADD CONSTRAINT projects_milestones_project_fk
        FOREIGN KEY (project) REFERENCES projects(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE projects_milestones
    ADD CONSTRAINT projects_milestones_description_document_fk
        FOREIGN KEY (description_document) REFERENCES documents(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- Names are unique within a project.
CREATE UNIQUE INDEX IF NOT EXISTS projects_milestones_project_name_unique
    ON projects_milestones(project, name);

-- A top-level task belongs to at most one milestone of its project
-- (sub-tasks never have one; enforced in app code). Deleting the
-- milestone unlinks its tasks.
ALTER TABLE tasks ADD COLUMN milestone UUID NULL;

ALTER TABLE tasks
    ADD CONSTRAINT tasks_milestone_fk
        FOREIGN KEY (milestone) REFERENCES projects_milestones(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS tasks_milestone_index ON tasks(milestone) WHERE milestone IS NOT NULL;

-- Boards can be restricted to tasks of one of these milestones (empty
-- means no milestone filter). Validated in app code; deleting a
-- milestone removes it from every board of its project.
ALTER TABLE projects_boards ADD COLUMN milestones UUID[] NOT NULL DEFAULT '{}';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE projects_boards DROP COLUMN IF EXISTS milestones;
DROP INDEX IF EXISTS tasks_milestone_index;
ALTER TABLE tasks DROP CONSTRAINT IF EXISTS tasks_milestone_fk;
ALTER TABLE tasks DROP COLUMN IF EXISTS milestone;
DROP TABLE IF EXISTS projects_milestones;
ALTER TABLE projects DROP COLUMN IF EXISTS milestones_enabled;
-- +goose StatementEnd
