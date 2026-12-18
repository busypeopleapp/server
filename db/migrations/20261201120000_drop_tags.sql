-- +goose Up
-- +goose StatementBegin
-- Tags are gone, replaced by labels (internal/pkg/labels): their tables,
-- the board tag filter, their activities and the `tag` activity subject.
-- Task tags were copied to labels before (migrate_tags_to_labels); page
-- tags were never released.
DELETE FROM projects_activities WHERE subject = 'tag' OR details = 'tags';

ALTER TYPE project_activity_subject RENAME TO project_activity_subject_old;

CREATE TYPE project_activity_subject AS ENUM (
    'task',
    'sub_task',
    'milestone',
    'member',
    'admin',
    'document',
    'sprint'
);

ALTER TABLE projects_activities
    ALTER COLUMN subject TYPE project_activity_subject
    USING subject::TEXT::project_activity_subject;

DROP TYPE project_activity_subject_old;

ALTER TABLE projects_boards DROP COLUMN IF EXISTS tags;
DROP TABLE IF EXISTS tasks_tags;
DROP TABLE IF EXISTS projects_tags;
DROP TABLE IF EXISTS documents_tagged;
DROP TABLE IF EXISTS documents_tags;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- The tag tables come back empty: their data went to labels.
-- Tags of a project. `priority` goes from 1 (top) to 5; names are unique
-- within a project, case-insensitively. `color` is a free-form UI color
-- (e.g. hex), like the tasks statuses one; `description` is optional
-- free text.
CREATE TABLE IF NOT EXISTS projects_tags
(
    id          UUID        NOT NULL DEFAULT uuidv7(),
    project     UUID        NOT NULL,
    name        TEXT        NOT NULL,
    priority    SMALLINT    NOT NULL DEFAULT 3,
    color       TEXT        NULL,
    description TEXT        NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE projects_tags ADD CONSTRAINT projects_tags_pk PRIMARY KEY (id);

ALTER TABLE projects_tags
    ADD CONSTRAINT projects_tags_project_fk
        FOREIGN KEY (project) REFERENCES projects(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE projects_tags
    ADD CONSTRAINT projects_tags_priority_check CHECK (priority BETWEEN 1 AND 5);

CREATE UNIQUE INDEX IF NOT EXISTS projects_tags_project_name_unique
    ON projects_tags(project, LOWER(name));

-- Tags of a task: any task, sub-tasks included, may have several tags
-- of its project (checked in app code). Deleting a task or a tag drops
-- its links.
CREATE TABLE IF NOT EXISTS tasks_tags
(
    task UUID NOT NULL,
    tag  UUID NOT NULL
);

ALTER TABLE tasks_tags ADD CONSTRAINT tasks_tags_pk PRIMARY KEY (task, tag);

ALTER TABLE tasks_tags
    ADD CONSTRAINT tasks_tags_task_fk
        FOREIGN KEY (task) REFERENCES tasks(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE tasks_tags
    ADD CONSTRAINT tasks_tags_tag_fk
        FOREIGN KEY (tag) REFERENCES projects_tags(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- The primary key serves lookups by task; this one the tag filter of
-- the task list and the tasks count of a tag.
CREATE INDEX IF NOT EXISTS tasks_tags_tag_index ON tasks_tags(tag);

-- Boards can be restricted to tasks having one of these tags (empty
-- means no tag filter). Validated in app code; deleting a tag removes
-- it from every board of its project.
ALTER TABLE projects_boards ADD COLUMN tags UUID[] NOT NULL DEFAULT '{}';

-- Activities about a project's tags. `subject_id` is the tag.
ALTER TYPE project_activity_subject ADD VALUE IF NOT EXISTS 'tag';

-- The tags of a workspace's pages: a name, unique in the workspace
-- whatever its case, and a colour of the palette.
CREATE TABLE IF NOT EXISTS documents_tags
(
    id         UUID        NOT NULL DEFAULT uuidv7(),
    workspace  UUID        NOT NULL,
    name       TEXT        NOT NULL,
    color      TEXT        NOT NULL DEFAULT 'gray',
    created_by UUID        NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_tags ADD CONSTRAINT documents_tags_pk PRIMARY KEY (id);
ALTER TABLE documents_tags ADD CONSTRAINT documents_tags_workspace_id_unique UNIQUE (workspace, id);
ALTER TABLE documents_tags ADD CONSTRAINT documents_tags_name_check CHECK (char_length(name) BETWEEN 1 AND 50);

ALTER TABLE documents_tags
    ADD CONSTRAINT documents_tags_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_tags
    ADD CONSTRAINT documents_tags_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;

CREATE UNIQUE INDEX IF NOT EXISTS documents_tags_name_unique ON documents_tags(workspace, LOWER(name));

CREATE TABLE IF NOT EXISTS documents_tagged
(
    document UUID NOT NULL,
    tag      UUID NOT NULL
);

ALTER TABLE documents_tagged ADD CONSTRAINT documents_tagged_pk PRIMARY KEY (document, tag);

ALTER TABLE documents_tagged
    ADD CONSTRAINT documents_tagged_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_tagged
    ADD CONSTRAINT documents_tagged_tag_fk
        FOREIGN KEY (tag) REFERENCES documents_tags(id) ON UPDATE CASCADE ON DELETE CASCADE;
-- +goose StatementEnd
