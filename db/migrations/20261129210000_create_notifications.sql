-- +goose Up
-- +goose StatementBegin
-- Members' notifications (internal/pkg/notifications): what happened, as
-- a kind and identifiers (data), read back through the API. A dedupe_key, when
-- set, makes one notification per user and key (a mention of a member in
-- a document's block notifies once).
CREATE TABLE IF NOT EXISTS notifications
(
    id         UUID        NOT NULL DEFAULT uuidv7(),
    workspace  UUID        NOT NULL,
    "user"     UUID        NOT NULL,
    kind       TEXT        NOT NULL,
    data       JSONB       NOT NULL DEFAULT '{}',
    dedupe_key TEXT        NULL,
    actor      UUID        NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    read_at    TIMESTAMPTZ NULL,
    emailed_at TIMESTAMPTZ NULL
);

ALTER TABLE notifications ADD CONSTRAINT notifications_pk PRIMARY KEY (id);

ALTER TABLE notifications
    ADD CONSTRAINT notifications_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE notifications
    ADD CONSTRAINT notifications_user_fk
        FOREIGN KEY ("user") REFERENCES users(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE notifications
    ADD CONSTRAINT notifications_actor_fk
        FOREIGN KEY (actor) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;

-- A member's notifications in a workspace, newest first; unread ones.
CREATE INDEX IF NOT EXISTS notifications_user_index ON notifications("user", workspace, id DESC);
CREATE INDEX IF NOT EXISTS notifications_unread_index ON notifications("user", workspace) WHERE read_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS notifications_key_unique ON notifications("user", dedupe_key) WHERE dedupe_key IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS notifications;
-- +goose StatementEnd
