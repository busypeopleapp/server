-- +goose Up
-- +goose StatementBegin

-- Most hours of calls per calendar month (UTC) of the workspaces with the
-- quota (NULL: unlimited): the duration of their calls, whoever is in them.
ALTER TABLE quotas ADD COLUMN IF NOT EXISTS call_hours INTEGER NULL CHECK (call_hours >= 0);

-- Why a call ended: `ended` (nobody left in it) becomes `empty`, and a call
-- ended for everyone tells by whom (`initiator`, `admin`) or that the
-- workspace used up its monthly call hours (`quota`).
ALTER TYPE chat_call_end RENAME VALUE 'ended' TO 'empty';
ALTER TYPE chat_call_end ADD VALUE IF NOT EXISTS 'initiator';
ALTER TYPE chat_call_end ADD VALUE IF NOT EXISTS 'admin';
ALTER TYPE chat_call_end ADD VALUE IF NOT EXISTS 'quota';

UPDATE chats_messages SET payload = jsonb_set(payload, '{state}', '"empty"')
WHERE kind = 'call' AND payload ->> 'state' = 'ended';

-- A workspace's calls of the month, for its call hours.
CREATE INDEX IF NOT EXISTS chats_calls_workspace_index ON chats_calls(workspace, started_at);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS chats_calls_workspace_index;

UPDATE chats_messages SET payload = jsonb_set(payload, '{state}', '"ended"')
WHERE kind = 'call' AND payload ->> 'state' IN ('empty', 'initiator', 'admin', 'quota');

ALTER TABLE chats_calls DROP CONSTRAINT IF EXISTS chats_calls_end_check;
ALTER TABLE chats_calls ALTER COLUMN end_reason TYPE TEXT;
UPDATE chats_calls SET end_reason = 'ended' WHERE end_reason IN ('empty', 'initiator', 'admin', 'quota');
DROP TYPE chat_call_end;
CREATE TYPE chat_call_end AS ENUM (
    'ended',
    'missed',
    'declined',
    'expired'
);
ALTER TABLE chats_calls ALTER COLUMN end_reason TYPE chat_call_end USING end_reason::chat_call_end;
ALTER TABLE chats_calls
    ADD CONSTRAINT chats_calls_end_check CHECK ((ended_at IS NULL) = (end_reason IS NULL));

ALTER TABLE quotas DROP COLUMN IF EXISTS call_hours;
-- +goose StatementEnd
