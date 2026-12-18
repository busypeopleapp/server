-- +goose Up
-- +goose StatementBegin
CREATE TYPE file_status AS ENUM (
    'pending',
    'ready'
);

CREATE TABLE IF NOT EXISTS files
(
    id             UUID             NOT NULL DEFAULT uuidv7(),
    workspace      UUID             NOT NULL,
    storage        UUID             NOT NULL,
    uploader       UUID             NULL,
    status         file_status      NOT NULL DEFAULT 'pending',
    name           VARCHAR(255)     NOT NULL,
    mime_type      VARCHAR(255)     NOT NULL,
    declared_bytes BIGINT           NOT NULL DEFAULT 0,
    size_bytes     BIGINT           NOT NULL DEFAULT 0,
    "path"         TEXT             NOT NULL,
    content_hash   BYTEA            NULL,
    created_at     TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    uploaded_at    TIMESTAMPTZ      NULL
);

ALTER TABLE files ADD CONSTRAINT files_pk PRIMARY KEY (id);
ALTER TABLE files ADD CONSTRAINT files_declared_bytes_check CHECK (declared_bytes >= 0);
ALTER TABLE files ADD CONSTRAINT files_size_bytes_check CHECK (size_bytes >= 0);

-- A ready row has always been through Upload, so it carries both the
-- measured size and the moment the bytes landed. Pending rows carry
-- neither. Keeping this as a constraint means a half-applied status
-- change fails the transaction instead of leaving an unreadable row.
ALTER TABLE files
    ADD CONSTRAINT files_ready_has_upload_check
        CHECK (status <> 'ready' OR uploaded_at IS NOT NULL);

ALTER TABLE files
    ADD CONSTRAINT files_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- RESTRICT, not CASCADE: a storage still holding objects must not be
-- deletable, otherwise its rows would vanish while the bytes stay on disk.
ALTER TABLE files
    ADD CONSTRAINT files_storage_fk
        FOREIGN KEY (storage) REFERENCES storages(id)
            ON UPDATE CASCADE ON DELETE RESTRICT;

ALTER TABLE files
    ADD CONSTRAINT files_uploader_fk
        FOREIGN KEY (uploader) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- Drives the workspace listing (ORDER BY created_at DESC) and the
-- per-workspace quota sum.
CREATE INDEX IF NOT EXISTS files_workspace_created_index
    ON files (workspace, created_at DESC);

-- Partial index sized for the abandoned-upload sweep
-- (SELECT/DELETE WHERE status = 'pending' AND created_at < cutoff).
CREATE INDEX IF NOT EXISTS files_pending_created_index
    ON files (created_at) WHERE status = 'pending';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS files;
DROP TYPE IF EXISTS file_status;
-- +goose StatementEnd
