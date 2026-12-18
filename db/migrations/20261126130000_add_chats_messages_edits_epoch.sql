-- +goose Up
-- +goose StatementBegin

-- The MLS epoch whose keys open the ciphertext of an encrypted message's
-- previous version.
ALTER TABLE chats_messages_edits ADD COLUMN IF NOT EXISTS epoch BIGINT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE chats_messages_edits DROP COLUMN IF EXISTS epoch;
-- +goose StatementEnd
