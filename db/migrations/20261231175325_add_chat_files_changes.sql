-- +goose Up
-- +goose StatementBegin

-- When an edit took a chat file out of its message, which it still belongs
-- to (`chat_message`): only its uploader and those who read the message's
-- edit history read it then, and its uploader may delete it or put it back.
ALTER TABLE files ADD COLUMN IF NOT EXISTS removed_at TIMESTAMPTZ NULL;

ALTER TABLE files
    ADD CONSTRAINT files_removed_at_check CHECK (removed_at IS NULL OR chat_message IS NOT NULL);

-- Uploaded chat files that no message has, for the sweep of those that bots
-- never attach.
CREATE INDEX IF NOT EXISTS files_chat_unattached_index ON files(uploaded_at)
    WHERE chat IS NOT NULL AND chat_message IS NULL AND status = 'ready';

-- The attachments a message had before an edit, in their order: id, name,
-- mime_type and size, which outlive the file. NULL for the versions stored
-- before this column, and in private chats.
ALTER TABLE chats_messages_edits ADD COLUMN IF NOT EXISTS files JSONB NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE chats_messages_edits DROP COLUMN IF EXISTS files;
DROP INDEX IF EXISTS files_chat_unattached_index;
ALTER TABLE files DROP CONSTRAINT IF EXISTS files_removed_at_check;
ALTER TABLE files DROP COLUMN IF EXISTS removed_at;
-- +goose StatementEnd
