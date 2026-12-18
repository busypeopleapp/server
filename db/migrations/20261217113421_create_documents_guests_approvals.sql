-- +goose Up
-- +goose StatementBegin

-- The approvals of page versions by people from outside the workspace
-- (internal/pkg/documents/README.md). They keep who approved, named as
-- they were then, as long as the version exists, when their invitation is
-- long gone: `guest` refers to nothing.
CREATE TABLE IF NOT EXISTS documents_guests_approvals
(
    document   UUID        NOT NULL,
    version    INT         NOT NULL,
    guest      UUID        NOT NULL,
    name       TEXT        NOT NULL,
    email      TEXT        NOT NULL,
    note       TEXT        NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_guests_approvals
    ADD CONSTRAINT documents_guests_approvals_pk PRIMARY KEY (document, version, guest);

ALTER TABLE documents_guests_approvals
    ADD CONSTRAINT documents_guests_approvals_note_check CHECK (CHAR_LENGTH(note) <= 1000);

ALTER TABLE documents_guests_approvals
    ADD CONSTRAINT documents_guests_approvals_version_fk
        FOREIGN KEY (document, version) REFERENCES documents_versions(document, version)
            ON UPDATE CASCADE ON DELETE CASCADE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_guests_approvals;
-- +goose StatementEnd
