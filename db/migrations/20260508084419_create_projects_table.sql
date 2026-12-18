-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS projects
(
    id             UUID                        NOT NULL DEFAULT uuidv7(),
    name           VARCHAR(128)                NOT NULL,
    description    VARCHAR(1024)               NULL,
    workspace      UUID                        NOT NULL,
    created_at     TIMESTAMPTZ                 NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ                 NOT NULL DEFAULT NOW()
);

ALTER TABLE projects ADD CONSTRAINT projects_pk PRIMARY KEY (id);
ALTER TABLE projects ADD CONSTRAINT projects_name_workspace_unique UNIQUE (name, workspace);

CREATE INDEX IF NOT EXISTS projects_workspace_index ON projects(workspace);

ALTER TABLE projects
    ADD CONSTRAINT projects_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS projects;
-- +goose StatementEnd
