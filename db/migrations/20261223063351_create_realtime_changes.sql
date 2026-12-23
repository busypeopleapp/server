-- +goose Up
-- +goose StatementBegin

-- The live changes the members' sockets are sent, so a client that was
-- away catches up on them: one row per change and audience, a user (their
-- id) or a whole workspace (its id). `id` is the one of the broker message
-- (a UUIDv7), which the live frame carries: the client's cursor. `frame`
-- is the type of that frame.
-- `content_hash` tells apart the changes saying different things: of those
-- saying the same (a task updated 200 times), a job keeps the last one.
-- Rows are only inserted by the transactions of the changes, so these never
-- wait for each other. No foreign key: a change must never fail for its
-- live event, and the rows are kept a few days only. See
-- internal/pkg/realtime/README.md.
CREATE TABLE IF NOT EXISTS realtime_changes
(
    id           UUID        NOT NULL,
    audience     UUID        NOT NULL,
    workspace    UUID        NULL,
    frame        TEXT        NOT NULL,
    data         JSONB       NULL,
    content_hash BYTEA       NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- An audience's changes in order, for the catch-up.
ALTER TABLE realtime_changes ADD CONSTRAINT realtime_changes_pk PRIMARY KEY (audience, id);
-- The changes saying the same, for the compaction.
CREATE INDEX IF NOT EXISTS realtime_changes_content_index ON realtime_changes(audience, content_hash, id);
-- The recent changes to compact, and the retention sweep.
CREATE INDEX IF NOT EXISTS realtime_changes_created_at_index ON realtime_changes(created_at);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS realtime_changes;

-- +goose StatementEnd
