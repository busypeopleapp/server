-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS documents
(
    id             UUID             NOT NULL DEFAULT uuidv7(),
    project        UUID             NOT NULL,
    name           VARCHAR(256)     NOT NULL,
    created_by     UUID             NULL,
    created_at     TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    archived_at    TIMESTAMPTZ      NULL
);

ALTER TABLE documents ADD CONSTRAINT documents_pk PRIMARY KEY (id);

ALTER TABLE documents
    ADD CONSTRAINT documents_project_fk
        FOREIGN KEY (project) REFERENCES projects(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE documents
    ADD CONSTRAINT documents_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- Partial index sized for the archived-doc cleanup ticker (DELETE WHERE archived_at < cutoff)
CREATE INDEX IF NOT EXISTS documents_archived_at_index ON documents(archived_at) WHERE archived_at IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents;
-- +goose StatementEnd
