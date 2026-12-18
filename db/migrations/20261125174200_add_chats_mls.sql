-- +goose Up
-- +goose StatementBegin

-- Private chats (see internal/pkg/chats/README.md): the server is the MLS
-- delivery service. It orders commits by epoch and keeps the welcomes for
-- new devices; it never parses MLS content.

-- A member added to a private chat on the server is a request until an
-- admin's client adds their devices to the MLS group (a commit with
-- welcomes): pending members read nothing.
ALTER TABLE chats_members ADD COLUMN IF NOT EXISTS mls_pending BOOLEAN NOT NULL DEFAULT FALSE;

-- MLS commits of a private chat, one per epoch: the commit at `epoch`
-- moves the group to `epoch + 1`.
CREATE TABLE IF NOT EXISTS chats_mls_commits
(
    workspace     UUID        NOT NULL,
    chat          UUID        NOT NULL,
    epoch         BIGINT      NOT NULL,
    "commit"      BYTEA       NOT NULL,
    sender        UUID        NULL,
    sender_device UUID        NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE chats_mls_commits ADD CONSTRAINT chats_mls_commits_pk PRIMARY KEY (workspace, chat, epoch);

ALTER TABLE chats_mls_commits
    ADD CONSTRAINT chats_mls_commits_chat_fk
        FOREIGN KEY (workspace, chat) REFERENCES chats(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_mls_commits
    ADD CONSTRAINT chats_mls_commits_sender_fk
        FOREIGN KEY (sender) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- MLS welcomes for devices added to a private chat's group, until the
-- device takes them.
CREATE TABLE IF NOT EXISTS chats_mls_welcomes
(
    workspace  UUID        NOT NULL,
    id         UUID        NOT NULL DEFAULT uuidv7(),
    chat       UUID        NOT NULL,
    device     UUID        NOT NULL,
    epoch      BIGINT      NOT NULL,
    welcome    BYTEA       NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE chats_mls_welcomes ADD CONSTRAINT chats_mls_welcomes_pk PRIMARY KEY (workspace, id);

ALTER TABLE chats_mls_welcomes
    ADD CONSTRAINT chats_mls_welcomes_chat_fk
        FOREIGN KEY (workspace, chat) REFERENCES chats(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_mls_welcomes
    ADD CONSTRAINT chats_mls_welcomes_device_fk
        FOREIGN KEY (device) REFERENCES e2ee_devices(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS chats_mls_welcomes_device_index ON chats_mls_welcomes(device, id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS chats_mls_welcomes;
DROP TABLE IF EXISTS chats_mls_commits;
ALTER TABLE chats_members DROP COLUMN IF EXISTS mls_pending;
-- +goose StatementEnd
