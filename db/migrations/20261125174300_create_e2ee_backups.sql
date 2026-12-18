-- +goose Up
-- +goose StatementBegin

-- Key backups of private chats (see internal/pkg/e2ee/README.md), one
-- per user like their identity. A random backup key, which only clients
-- see, encrypts an append-only list of chunks; the server stores the key
-- wrapped twice and the chunks, and only sees their size.

-- The backup key, wrapped by the recovery key and by the master password
-- (derived on the device with `password_method`, its parameters in
-- `password_params`). A new backup key is a new `version`: the chunks of
-- the previous one go.
CREATE TABLE IF NOT EXISTS e2ee_backups
(
    "user"          UUID        NOT NULL,
    version         INTEGER     NOT NULL DEFAULT 1,
    recovery_wrap   BYTEA       NOT NULL,
    password_wrap   BYTEA       NOT NULL,
    password_method TEXT        NOT NULL,
    password_params BYTEA       NOT NULL,
    chunks_count    BIGINT      NOT NULL DEFAULT 0,
    size_bytes      BIGINT      NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE e2ee_backups ADD CONSTRAINT e2ee_backups_pk PRIMARY KEY ("user");

ALTER TABLE e2ee_backups
    ADD CONSTRAINT e2ee_backups_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- Argon2id for now; a server-side guess limit (OPRF) may come later.
ALTER TABLE e2ee_backups
    ADD CONSTRAINT e2ee_backups_password_method_check CHECK (password_method IN ('argon2id'));

-- Encrypted chunks of a backup: per-epoch read keys, attachment keys, the
-- encrypted signing key. A chunk's workspace, when it has one, lets that
-- workspace withhold it on restore when it turns recovery off.
CREATE TABLE IF NOT EXISTS e2ee_backup_chunks
(
    id         UUID        NOT NULL DEFAULT uuidv7(),
    "user"     UUID        NOT NULL,
    workspace  UUID        NULL,
    chunk      BYTEA       NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE e2ee_backup_chunks ADD CONSTRAINT e2ee_backup_chunks_pk PRIMARY KEY (id);

ALTER TABLE e2ee_backup_chunks
    ADD CONSTRAINT e2ee_backup_chunks_backup_fk
        FOREIGN KEY ("user") REFERENCES e2ee_backups("user")
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE e2ee_backup_chunks
    ADD CONSTRAINT e2ee_backup_chunks_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS e2ee_backup_chunks_user_index ON e2ee_backup_chunks("user", id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS e2ee_backup_chunks;
DROP TABLE IF EXISTS e2ee_backups;
-- +goose StatementEnd
