-- +goose Up
-- +goose StatementBegin

-- What a message carried besides its text before an edit: the actions
-- (buttons) an integration's bot put under it.
ALTER TABLE chats_messages_edits ADD COLUMN IF NOT EXISTS payload JSONB NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE chats_messages_edits DROP COLUMN IF EXISTS payload;
-- +goose StatementEnd
