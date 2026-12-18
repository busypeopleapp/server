-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS documents_versions
(
    id            UUID          NOT NULL DEFAULT uuidv7(),
    document      UUID          NOT NULL,
    version       INTEGER       NOT NULL,
    diff          JSONB         NOT NULL,
    created_at    TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_versions ADD CONSTRAINT documents_versions_pk PRIMARY KEY (id);

ALTER TABLE documents_versions ADD CONSTRAINT documents_versions_version_check CHECK (version >= 1);

ALTER TABLE documents_versions
    ADD CONSTRAINT documents_versions_document_fk
        FOREIGN KEY (document) REFERENCES documents(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE UNIQUE INDEX IF NOT EXISTS documents_versions_unique ON documents_versions(document, version);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_versions;
-- +goose StatementEnd
