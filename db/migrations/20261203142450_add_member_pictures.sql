-- +goose Up
-- +goose StatementBegin

-- Profile pictures (internal/pkg/files/README.md, internal/pkg/workspaces/README.md).
-- A member has one picture per workspace: a file marked `profile_picture`,
-- left out of the workspace file list, read by the workspace's members, and
-- its `avatar` renditions. A file is a profile picture, a chat file or a call
-- background, never two of them.
ALTER TYPE file_variant_kind ADD VALUE IF NOT EXISTS 'avatar';

ALTER TABLE files ADD COLUMN IF NOT EXISTS profile_picture BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE files
    ADD CONSTRAINT files_profile_picture_check CHECK (NOT profile_picture OR (chat IS NULL AND NOT background));

-- The member's picture in the workspace and its dominant colour (#rrggbb),
-- shown behind it while it loads. Deleting the file clears both.
ALTER TABLE users_workspaces ADD COLUMN IF NOT EXISTS picture UUID NULL;
ALTER TABLE users_workspaces ADD COLUMN IF NOT EXISTS picture_color VARCHAR(7) NULL;

ALTER TABLE users_workspaces
    ADD CONSTRAINT users_workspaces_picture_fk
        FOREIGN KEY (picture) REFERENCES files(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

ALTER TABLE users_workspaces
    ADD CONSTRAINT users_workspaces_picture_color_check
        CHECK (picture_color IS NULL OR picture_color ~ '^#[0-9a-f]{6}$');

-- The picture's member, when a file is deleted (the foreign key's action).
CREATE INDEX IF NOT EXISTS users_workspaces_picture_index ON users_workspaces(picture) WHERE picture IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS users_workspaces_picture_index;
ALTER TABLE users_workspaces DROP CONSTRAINT IF EXISTS users_workspaces_picture_color_check;
ALTER TABLE users_workspaces DROP CONSTRAINT IF EXISTS users_workspaces_picture_fk;
ALTER TABLE users_workspaces DROP COLUMN IF EXISTS picture_color;
ALTER TABLE users_workspaces DROP COLUMN IF EXISTS picture;
ALTER TABLE files DROP CONSTRAINT IF EXISTS files_profile_picture_check;
ALTER TABLE files DROP COLUMN IF EXISTS profile_picture;
-- The 'avatar' value stays in file_variant_kind: PostgreSQL cannot drop an
-- enum value. Its rows went with their files.
-- +goose StatementEnd
