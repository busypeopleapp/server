-- +goose Up
-- +goose StatementBegin
-- Co-editing of documents (internal/pkg/documents): the server orders the
-- ProseMirror steps clients send (documents_steps, numbered from 1 per
-- document), and clients send snapshots as document versions.
-- documents_collab holds the step version reached, the oldest step kept
-- (base_version: steps up to it are gone), and the latest snapshot: the
-- document version holding the content at snapshot_steps.
CREATE TABLE IF NOT EXISTS documents_collab
(
    document         UUID        NOT NULL,
    version          INT         NOT NULL DEFAULT 0,
    base_version     INT         NOT NULL DEFAULT 0,
    snapshot_version INT         NULL,
    snapshot_steps   INT         NOT NULL DEFAULT 0,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_collab ADD CONSTRAINT documents_collab_pk PRIMARY KEY (document);
ALTER TABLE documents_collab
    ADD CONSTRAINT documents_collab_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;

CREATE TABLE IF NOT EXISTS documents_steps
(
    document   UUID        NOT NULL,
    version    INT         NOT NULL,
    step       JSONB       NOT NULL,
    client_id  TEXT        NOT NULL,
    author     UUID        NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_steps ADD CONSTRAINT documents_steps_pk PRIMARY KEY (document, version);
ALTER TABLE documents_steps
    ADD CONSTRAINT documents_steps_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_steps
    ADD CONSTRAINT documents_steps_author_fk
        FOREIGN KEY (author) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_steps;
DROP TABLE IF EXISTS documents_collab;
-- +goose StatementEnd
