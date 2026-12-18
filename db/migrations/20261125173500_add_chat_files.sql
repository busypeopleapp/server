-- +goose Up
-- +goose StatementBegin

-- Chat attachments (internal/pkg/chats/README.md). A file registered for
-- a chat (`chat`) is readable only by that chat's members and is left out
-- of the workspace file list; `chat_message` is the one message it is
-- attached to, NULL until the message is sent.
--
-- Neither column is a foreign key: message partitions must stay droppable,
-- and a file whose chat is gone must stay unreadable (never fall back to
-- workspace-wide access) until the chat deletion removes it with its bytes.
ALTER TABLE files ADD COLUMN IF NOT EXISTS chat UUID NULL;
ALTER TABLE files ADD COLUMN IF NOT EXISTS chat_message UUID NULL;

ALTER TABLE files
    ADD CONSTRAINT files_chat_message_check CHECK (chat_message IS NULL OR chat IS NOT NULL);

-- A chat's files, to delete them with the chat.
CREATE INDEX IF NOT EXISTS files_chat_index ON files(workspace, chat) WHERE chat IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS files_chat_index;
ALTER TABLE files DROP CONSTRAINT IF EXISTS files_chat_message_check;
ALTER TABLE files DROP COLUMN IF EXISTS chat_message;
ALTER TABLE files DROP COLUMN IF EXISTS chat;
-- +goose StatementEnd
