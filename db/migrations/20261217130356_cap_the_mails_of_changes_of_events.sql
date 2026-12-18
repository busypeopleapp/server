-- +goose Up
-- +goose StatementBegin

-- How many mails telling changes of events each person outside the workspace
-- was sent on a day (UTC): whoever changes an event again and again stops
-- mailing them (internal/pkg/guests/README.md).
CREATE TABLE IF NOT EXISTS guests_mails_sent
(
    workspace UUID    NOT NULL,
    day       DATE    NOT NULL,
    email     TEXT    NOT NULL,
    sent      INTEGER NOT NULL DEFAULT 1
);

ALTER TABLE guests_mails_sent
    ADD CONSTRAINT guests_mails_sent_pk PRIMARY KEY (workspace, day, email);

ALTER TABLE guests_mails_sent
    ADD CONSTRAINT guests_mails_sent_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS guests_mails_sent;
-- +goose StatementEnd
