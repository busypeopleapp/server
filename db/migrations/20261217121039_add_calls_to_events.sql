-- +goose Up
-- +goose StatementBegin

-- Events may have a call, which then belongs to the event, or to one
-- occurrence of a series (its original start), instead of a chat
-- (internal/pkg/calendars/README.md).
ALTER TABLE calendars_events ADD COLUMN IF NOT EXISTS call_enabled BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE calendars_events
    ADD CONSTRAINT calendars_events_call_check CHECK (NOT (all_day AND call_enabled));

ALTER TABLE chats_calls ALTER COLUMN chat DROP NOT NULL;
ALTER TABLE chats_calls ADD COLUMN IF NOT EXISTS event UUID NULL;
ALTER TABLE chats_calls ADD COLUMN IF NOT EXISTS occurrence TIMESTAMPTZ NULL;

-- The call of a deleted event stays, without it: its time counts in the
-- workspace's monthly call hours.
ALTER TABLE chats_calls
    ADD CONSTRAINT chats_calls_event_fk
        FOREIGN KEY (workspace, event) REFERENCES calendars_events(workspace, id)
            ON UPDATE CASCADE ON DELETE SET NULL (event);

ALTER TABLE chats_calls
    ADD CONSTRAINT chats_calls_target_check CHECK (NUM_NONNULLS(chat, event) <= 1);

CREATE INDEX IF NOT EXISTS chats_calls_event_index ON chats_calls(workspace, event) WHERE event IS NOT NULL;

-- One ongoing call per event or occurrence.
CREATE UNIQUE INDEX IF NOT EXISTS chats_calls_event_ongoing_unique ON chats_calls(workspace, event, occurrence)
    NULLS NOT DISTINCT WHERE ended_at IS NULL AND event IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM chats_calls WHERE chat IS NULL;
ALTER TABLE chats_calls DROP CONSTRAINT IF EXISTS chats_calls_target_check;
ALTER TABLE chats_calls DROP COLUMN IF EXISTS occurrence;
ALTER TABLE chats_calls DROP COLUMN IF EXISTS event;
ALTER TABLE chats_calls ALTER COLUMN chat SET NOT NULL;
ALTER TABLE calendars_events DROP CONSTRAINT IF EXISTS calendars_events_call_check;
ALTER TABLE calendars_events DROP COLUMN IF EXISTS call_enabled;
-- +goose StatementEnd
