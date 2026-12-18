-- +goose Up
-- +goose StatementBegin
-- What the latest version of each document references (mentions, page
-- links, quoted messages, event cards, widget targets, to-dos' tasks),
-- rebuilt on every version: backlinks, and the live reference events.
-- Targets are not foreign keys: a reference stays when its target goes,
-- and reads as deleted.
CREATE TYPE documents_reference_kind AS ENUM ('member', 'group', 'page', 'task', 'project', 'message', 'event');

CREATE TABLE IF NOT EXISTS documents_references
(
    workspace UUID                     NOT NULL,
    document  UUID                     NOT NULL,
    kind      documents_reference_kind NOT NULL,
    target    UUID                     NOT NULL
);

ALTER TABLE documents_references ADD CONSTRAINT documents_references_pk PRIMARY KEY (document, kind, target);

ALTER TABLE documents_references
    ADD CONSTRAINT documents_references_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_references
    ADD CONSTRAINT documents_references_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id) ON UPDATE CASCADE ON DELETE CASCADE;

-- Who references a target.
CREATE INDEX IF NOT EXISTS documents_references_target_index ON documents_references(workspace, kind, target);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_references;
DROP TYPE IF EXISTS documents_reference_kind;
-- +goose StatementEnd
