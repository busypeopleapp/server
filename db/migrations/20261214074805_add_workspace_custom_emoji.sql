-- +goose Up
-- +goose StatementBegin

-- Custom emoji of a workspace (internal/pkg/customemoji/README.md). An emoji
-- is its image file, marked `emoji`: left out of the workspace file list,
-- read by the workspace's members, and changed only through the emoji routes.
-- A file is a profile picture, an emoji, a chat file or a call background,
-- never two of them.
ALTER TABLE files ADD COLUMN IF NOT EXISTS emoji BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE files
    ADD CONSTRAINT files_emoji_check CHECK (NOT emoji OR (chat IS NULL AND NOT background AND NOT profile_picture));

-- An emoji is only added and deleted: its shortcode and image never change.
-- A deleted emoji stays as a tombstone, without its file, so its shortcode is
-- never used again in the workspace: a `:shortcode:` written before keeps its
-- meaning. Deleting the file (the workspace's purge) clears `file`.
CREATE TABLE IF NOT EXISTS workspaces_emoji
(
    id         UUID        NOT NULL DEFAULT uuidv7(),
    workspace  UUID        NOT NULL,
    shortcode  VARCHAR(32) NOT NULL,
    file       UUID        NULL,
    created_by UUID        NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ NULL,
    deleted_by UUID        NULL
);

ALTER TABLE workspaces_emoji ADD CONSTRAINT workspaces_emoji_pk PRIMARY KEY (id);

ALTER TABLE workspaces_emoji
    ADD CONSTRAINT workspaces_emoji_shortcode_unique UNIQUE (workspace, shortcode);

ALTER TABLE workspaces_emoji
    ADD CONSTRAINT workspaces_emoji_shortcode_check CHECK (shortcode ~ '^[a-z0-9_-]{2,32}$');

ALTER TABLE workspaces_emoji
    ADD CONSTRAINT workspaces_emoji_deleted_check CHECK (deleted_at IS NULL OR file IS NULL);

ALTER TABLE workspaces_emoji
    ADD CONSTRAINT workspaces_emoji_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE workspaces_emoji
    ADD CONSTRAINT workspaces_emoji_file_fk
        FOREIGN KEY (file) REFERENCES files(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

ALTER TABLE workspaces_emoji
    ADD CONSTRAINT workspaces_emoji_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

ALTER TABLE workspaces_emoji
    ADD CONSTRAINT workspaces_emoji_deleted_by_fk
        FOREIGN KEY (deleted_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- The emoji of a file, when it is deleted (the foreign key's action), and a
-- member's emoji (erasure).
CREATE INDEX IF NOT EXISTS workspaces_emoji_file_index ON workspaces_emoji(file) WHERE file IS NOT NULL;
CREATE INDEX IF NOT EXISTS workspaces_emoji_created_by_index
    ON workspaces_emoji(workspace, created_by) WHERE created_by IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS workspaces_emoji;
ALTER TABLE files DROP CONSTRAINT IF EXISTS files_emoji_check;
ALTER TABLE files DROP COLUMN IF EXISTS emoji;
-- +goose StatementEnd
