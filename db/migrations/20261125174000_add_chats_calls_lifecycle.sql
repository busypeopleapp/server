-- +goose Up
-- +goose StatementBegin

-- Calls (see internal/pkg/chats/README.md): the call message telling the
-- chat about a call, and how it ended. Media goes through an SFU, not
-- implemented yet; the server runs the lifecycle and hands out room tokens.
CREATE TYPE chat_call_end AS ENUM (
    'ended',
    'missed',
    'declined',
    'expired'
);

ALTER TABLE chats_calls ADD COLUMN IF NOT EXISTS message UUID NULL;
ALTER TABLE chats_calls ADD COLUMN IF NOT EXISTS ring BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE chats_calls ADD COLUMN IF NOT EXISTS end_reason chat_call_end NULL;
ALTER TABLE chats_calls ADD COLUMN IF NOT EXISTS ended_by UUID NULL;

ALTER TABLE chats_calls
    ADD CONSTRAINT chats_calls_end_check CHECK ((ended_at IS NULL) = (end_reason IS NULL));

-- One call at a time per chat.
CREATE UNIQUE INDEX IF NOT EXISTS chats_calls_ongoing_unique
    ON chats_calls(workspace, chat) WHERE ended_at IS NULL;

-- A chat's call history, and the calls the sweep looks at.
CREATE INDEX IF NOT EXISTS chats_calls_chat_index ON chats_calls(workspace, chat, started_at DESC);
CREATE INDEX IF NOT EXISTS chats_calls_ongoing_index ON chats_calls(started_at) WHERE ended_at IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS chats_calls_ongoing_index;
DROP INDEX IF EXISTS chats_calls_chat_index;
DROP INDEX IF EXISTS chats_calls_ongoing_unique;
ALTER TABLE chats_calls DROP CONSTRAINT IF EXISTS chats_calls_end_check;
ALTER TABLE chats_calls DROP COLUMN IF EXISTS ended_by;
ALTER TABLE chats_calls DROP COLUMN IF EXISTS end_reason;
ALTER TABLE chats_calls DROP COLUMN IF EXISTS ring;
ALTER TABLE chats_calls DROP COLUMN IF EXISTS message;
DROP TYPE IF EXISTS chat_call_end;
-- +goose StatementEnd
