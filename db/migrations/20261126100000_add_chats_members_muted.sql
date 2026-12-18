-- +goose Up
-- +goose StatementBegin

-- A member mutes a chat until a date (`muted_until`) or until they turn it
-- back on (`muted_until` NULL).
ALTER TABLE chats_members ADD COLUMN IF NOT EXISTS muted BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE chats_members SET muted = TRUE WHERE muted_until IS NOT NULL;

ALTER TABLE chats_members
    ADD CONSTRAINT chats_members_muted_check CHECK (muted OR muted_until IS NULL);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE chats_members DROP CONSTRAINT IF EXISTS chats_members_muted_check;
-- A mute without an end date cannot be kept.
ALTER TABLE chats_members DROP COLUMN IF EXISTS muted;
-- +goose StatementEnd
