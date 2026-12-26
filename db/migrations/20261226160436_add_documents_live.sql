-- +goose Up
-- +goose StatementBegin

-- The pages an integration writes live, for a transcript for instance: each
-- save replaces the content of "version", which only it wrote, until
-- another version is saved or no save comes before "expires_at".
CREATE TABLE IF NOT EXISTS documents_live
(
    document   UUID        NOT NULL,
    version    INT         NOT NULL,
    writer     UUID        NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL
);

ALTER TABLE documents_live ADD CONSTRAINT documents_live_pk PRIMARY KEY (document);

ALTER TABLE documents_live
    ADD CONSTRAINT documents_live_version_fk
        FOREIGN KEY (document, version) REFERENCES documents_versions(document, version)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE documents_live
    ADD CONSTRAINT documents_live_writer_fk
        FOREIGN KEY (writer) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS documents_live_expires_index ON documents_live(expires_at);
CREATE INDEX IF NOT EXISTS documents_live_writer_index ON documents_live(writer);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_live;
-- +goose StatementEnd
