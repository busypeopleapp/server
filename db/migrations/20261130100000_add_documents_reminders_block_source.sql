-- +goose Up
-- +goose StatementBegin
-- What a reminder came from (internal/pkg/documents): a date mention of a
-- page asking for it, the first date of a to-do, or a chat's /remindme.
CREATE TYPE document_reminder_source AS ENUM (
    'mention',
    'todo',
    'chat'
);

-- block is the busypeople.id of the page's top-level block holding the
-- date, kept up to date by saves; disabled_at is when its member turned it
-- off (it is then not sent). A chat reminder has no page: it names its
-- chat, maybe a message of it, and maybe a note (never in a private chat,
-- whose content stays end-to-end encrypted).
ALTER TABLE documents_reminders
    ALTER COLUMN document DROP NOT NULL,
    ADD COLUMN block       UUID                     NULL,
    ADD COLUMN source      document_reminder_source NOT NULL DEFAULT 'mention',
    ADD COLUMN disabled_at TIMESTAMPTZ              NULL,
    ADD COLUMN chat        UUID                     NULL,
    ADD COLUMN message     UUID                     NULL,
    ADD COLUMN note        TEXT                     NULL;

-- The reminders of a to-do linked to a task carry the task in their key.
UPDATE documents_reminders SET source = 'todo' WHERE array_length(string_to_array(mention_key, '|'), 1) = 4;

ALTER TABLE documents_reminders ALTER COLUMN source DROP DEFAULT;

ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_chat_fk
        FOREIGN KEY (workspace, chat) REFERENCES chats(workspace, id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_message_fk
        FOREIGN KEY (workspace, message) REFERENCES chats_messages(workspace, id)
            ON UPDATE CASCADE ON DELETE SET NULL (message);
ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_target_check CHECK (
        (source = 'chat') = (chat IS NOT NULL)
        AND (source = 'chat') = (document IS NULL)
        AND (note IS NULL OR (source = 'chat' AND char_length(note) BETWEEN 1 AND 1000))
    );

-- The reminders not sent yet and not turned off, by date.
DROP INDEX IF EXISTS documents_reminders_due_index;
CREATE INDEX IF NOT EXISTS documents_reminders_due_index ON documents_reminders(remind_date)
    WHERE sent_at IS NULL AND disabled_at IS NULL;
-- A member's reminders in a workspace, by date.
CREATE INDEX IF NOT EXISTS documents_reminders_user_index ON documents_reminders(workspace, "user", remind_date);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS documents_reminders_user_index;
DROP INDEX IF EXISTS documents_reminders_due_index;
CREATE INDEX IF NOT EXISTS documents_reminders_due_index ON documents_reminders(remind_date) WHERE sent_at IS NULL;
DELETE FROM documents_reminders WHERE source = 'chat';
ALTER TABLE documents_reminders DROP CONSTRAINT IF EXISTS documents_reminders_target_check;
ALTER TABLE documents_reminders DROP CONSTRAINT IF EXISTS documents_reminders_message_fk;
ALTER TABLE documents_reminders DROP CONSTRAINT IF EXISTS documents_reminders_chat_fk;
ALTER TABLE documents_reminders
    DROP COLUMN note, DROP COLUMN message, DROP COLUMN chat,
    DROP COLUMN disabled_at, DROP COLUMN source, DROP COLUMN block,
    ALTER COLUMN document SET NOT NULL;
DROP TYPE IF EXISTS document_reminder_source;
-- +goose StatementEnd
