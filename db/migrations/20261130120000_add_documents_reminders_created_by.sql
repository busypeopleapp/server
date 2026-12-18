-- +goose Up
-- +goose StatementBegin
-- created_by is who set a chat reminder (internal/pkg/documents): its
-- member, or another member reminding them (/remind @paul); null for the
-- reminders of pages, recorded by saves.
ALTER TABLE documents_reminders ADD COLUMN created_by UUID NULL;

UPDATE documents_reminders SET created_by = "user" WHERE source = 'chat';

ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;

-- The reminders a member set for others.
CREATE INDEX IF NOT EXISTS documents_reminders_created_by_index ON documents_reminders(workspace, created_by)
    WHERE created_by IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS documents_reminders_created_by_index;
ALTER TABLE documents_reminders DROP CONSTRAINT IF EXISTS documents_reminders_created_by_fk;
ALTER TABLE documents_reminders DROP COLUMN created_by;
-- +goose StatementEnd
