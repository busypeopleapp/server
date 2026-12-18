-- +goose Up
-- +goose StatementBegin
-- The pages a workspace's admins pin for newcomers to read first
-- (internal/pkg/documents), by position. A page trashed stays pinned, hidden
-- until restored; deleted, it is unpinned.
CREATE TABLE IF NOT EXISTS documents_start_here
(
    workspace UUID        NOT NULL,
    document  UUID        NOT NULL,
    position  INTEGER     NOT NULL,
    pinned_by UUID        NULL,
    pinned_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_start_here ADD CONSTRAINT documents_start_here_pk PRIMARY KEY (workspace, document);

ALTER TABLE documents_start_here
    ADD CONSTRAINT documents_start_here_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE documents_start_here
    ADD CONSTRAINT documents_start_here_document_fk
        FOREIGN KEY (document) REFERENCES documents(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE documents_start_here
    ADD CONSTRAINT documents_start_here_pinned_by_fk
        FOREIGN KEY (pinned_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_start_here;
-- +goose StatementEnd
