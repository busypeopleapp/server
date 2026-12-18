-- +goose Up
-- +goose StatementBegin
-- The pages a group's or a project's members read first
-- (internal/pkg/documents), by position: exactly one of "group" and
-- project is set. A page trashed stays pinned, hidden until restored;
-- deleted, it is unpinned, and the list goes with its group or project.
CREATE TABLE IF NOT EXISTS documents_start_here_teams
(
    workspace UUID        NOT NULL,
    "group"   UUID        NULL,
    project   UUID        NULL,
    document  UUID        NOT NULL,
    position  INTEGER     NOT NULL,
    pinned_by UUID        NULL,
    pinned_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_start_here_teams
    ADD CONSTRAINT documents_start_here_teams_one_team CHECK (num_nonnulls("group", project) = 1);

CREATE UNIQUE INDEX IF NOT EXISTS documents_start_here_teams_unique
    ON documents_start_here_teams (COALESCE("group", project), document);

ALTER TABLE documents_start_here_teams
    ADD CONSTRAINT documents_start_here_teams_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE documents_start_here_teams
    ADD CONSTRAINT documents_start_here_teams_group_fk
        FOREIGN KEY ("group") REFERENCES workspaces_groups(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE documents_start_here_teams
    ADD CONSTRAINT documents_start_here_teams_project_fk
        FOREIGN KEY (project) REFERENCES projects(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE documents_start_here_teams
    ADD CONSTRAINT documents_start_here_teams_document_fk
        FOREIGN KEY (document) REFERENCES documents(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE documents_start_here_teams
    ADD CONSTRAINT documents_start_here_teams_pinned_by_fk
        FOREIGN KEY (pinned_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS documents_start_here_teams_group_index
    ON documents_start_here_teams ("group") WHERE "group" IS NOT NULL;
CREATE INDEX IF NOT EXISTS documents_start_here_teams_project_index
    ON documents_start_here_teams (project) WHERE project IS NOT NULL;
CREATE INDEX IF NOT EXISTS documents_start_here_teams_document_index ON documents_start_here_teams (document);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_start_here_teams;
-- +goose StatementEnd
