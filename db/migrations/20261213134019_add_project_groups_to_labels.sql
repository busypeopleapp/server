-- +goose Up
-- +goose StatementBegin

-- A project group's label categories (internal/pkg/labels), shared by its
-- projects: `project_group` set, `project` NULL. A category belongs to a
-- project, a group or the workspace's pages, never two of them.
--
-- Names stay unique in each scope here; that a project's names and its
-- group's are unique together is checked in app code, under a lock of the
-- group row.
ALTER TABLE labels_keys ADD COLUMN IF NOT EXISTS project_group UUID NULL;

ALTER TABLE labels_keys
    ADD CONSTRAINT labels_keys_project_group_fk
        FOREIGN KEY (project_group) REFERENCES projects_groups(id) ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE labels_keys
    ADD CONSTRAINT labels_keys_one_scope_check CHECK (project IS NULL OR project_group IS NULL);

DROP INDEX IF EXISTS labels_keys_name_unique;
DROP INDEX IF EXISTS labels_keys_short_unique;
CREATE UNIQUE INDEX IF NOT EXISTS labels_keys_name_unique
    ON labels_keys(workspace, project, project_group, LOWER(name)) NULLS NOT DISTINCT;
CREATE UNIQUE INDEX IF NOT EXISTS labels_keys_short_unique
    ON labels_keys(workspace, project, project_group, LOWER(short)) NULLS NOT DISTINCT
    WHERE short IS NOT NULL;
-- A group's categories.
CREATE INDEX IF NOT EXISTS labels_keys_project_group_index
    ON labels_keys(project_group) WHERE project_group IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM labels_keys WHERE project_group IS NOT NULL;
DROP INDEX IF EXISTS labels_keys_project_group_index;
DROP INDEX IF EXISTS labels_keys_short_unique;
DROP INDEX IF EXISTS labels_keys_name_unique;
CREATE UNIQUE INDEX IF NOT EXISTS labels_keys_name_unique
    ON labels_keys(workspace, project, LOWER(name)) NULLS NOT DISTINCT;
CREATE UNIQUE INDEX IF NOT EXISTS labels_keys_short_unique
    ON labels_keys(workspace, project, LOWER(short)) NULLS NOT DISTINCT
    WHERE short IS NOT NULL;
ALTER TABLE labels_keys DROP CONSTRAINT IF EXISTS labels_keys_one_scope_check;
ALTER TABLE labels_keys DROP CONSTRAINT IF EXISTS labels_keys_project_group_fk;
ALTER TABLE labels_keys DROP COLUMN IF EXISTS project_group;
-- +goose StatementEnd
