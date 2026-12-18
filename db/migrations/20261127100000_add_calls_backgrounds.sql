-- +goose Up
-- +goose StatementBegin

-- Custom call backgrounds (internal/pkg/chats/README.md). A file registered
-- as a background (`background`) is left out of the workspace file list and
-- read by its uploader, or by the whole workspace once shared; a file is a
-- background or a chat file, never both.
ALTER TABLE files ADD COLUMN IF NOT EXISTS background BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE files
    ADD CONSTRAINT files_background_check CHECK (NOT background OR chat IS NULL);

-- A background is its image file: `owner` added it, `shared` shows it to
-- the whole workspace. It goes with its file.
CREATE TABLE IF NOT EXISTS chats_call_backgrounds
(
    workspace  UUID        NOT NULL,
    file       UUID        NOT NULL,
    owner      UUID        NOT NULL,
    shared     BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE chats_call_backgrounds ADD CONSTRAINT chats_call_backgrounds_pk PRIMARY KEY (file);

ALTER TABLE chats_call_backgrounds
    ADD CONSTRAINT chats_call_backgrounds_file_fk
        FOREIGN KEY (file) REFERENCES files(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_call_backgrounds
    ADD CONSTRAINT chats_call_backgrounds_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_call_backgrounds
    ADD CONSTRAINT chats_call_backgrounds_owner_fk
        FOREIGN KEY (owner) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- A user's backgrounds, and a workspace's shared ones.
CREATE INDEX IF NOT EXISTS chats_call_backgrounds_owner_index ON chats_call_backgrounds(workspace, owner);
CREATE INDEX IF NOT EXISTS chats_call_backgrounds_shared_index
    ON chats_call_backgrounds(workspace) WHERE shared;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS chats_call_backgrounds;
ALTER TABLE files DROP CONSTRAINT IF EXISTS files_background_check;
ALTER TABLE files DROP COLUMN IF EXISTS background;
-- +goose StatementEnd
