-- +goose Up
-- +goose StatementBegin
-- Reminders of the date mentions of pages (internal/pkg/documents): a
-- member is reminded at a mention's date, at its time in its zone, or at
-- 9:00 in the member's time zone without a time. mention_key names the
-- mention in the page (its date, time and zone): a reminder whose mention
-- is gone is dropped unless sent.
CREATE TABLE IF NOT EXISTS documents_reminders
(
    id          UUID        NOT NULL DEFAULT uuidv7(),
    workspace   UUID        NOT NULL,
    document    UUID        NOT NULL,
    "user"      UUID        NOT NULL,
    mention_key TEXT        NOT NULL,
    remind_date DATE        NOT NULL,
    remind_time TIME        NULL,
    zone        TEXT        NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    sent_at     TIMESTAMPTZ NULL
);

ALTER TABLE documents_reminders ADD CONSTRAINT documents_reminders_pk PRIMARY KEY (id);
ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_mention_unique UNIQUE (document, "user", mention_key);

ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_user_fk
        FOREIGN KEY ("user") REFERENCES users(id) ON UPDATE CASCADE ON DELETE CASCADE;

-- The reminders not sent yet, by date.
CREATE INDEX IF NOT EXISTS documents_reminders_due_index ON documents_reminders(remind_date) WHERE sent_at IS NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_reminders;
-- +goose StatementEnd
