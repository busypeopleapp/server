-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS mails
(
    id                     UUID                NOT NULL DEFAULT uuidv7(),
    created_at             TIMESTAMPTZ         NOT NULL DEFAULT NOW(),
    sent_at                TIMESTAMPTZ         NULL,
    expires_at             TIMESTAMPTZ         NOT NULL,
    opened_at              TIMESTAMPTZ         NULL,
    recipient              UUID                NOT NULL,
    workspace              UUID                NULL,
    "subject"              TEXT                NOT NULL,
    "data"                 BYTEA               NOT NULL,
    retries                SMALLINT            NOT NULL DEFAULT 0 CHECK (retries BETWEEN 0 AND 255),
    fatal                  BOOLEAN             NOT NULL DEFAULT FALSE
);

ALTER TABLE mails ADD CONSTRAINT mails_pk PRIMARY KEY (id);

ALTER TABLE mails
    ADD CONSTRAINT mails_recipient_fk
        FOREIGN KEY (recipient) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE mails
    ADD CONSTRAINT mails_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS mails_to_send_idx ON mails(created_at, sent_at, expires_at, retries, fatal);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS mails;
-- +goose StatementEnd
