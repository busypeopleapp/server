-- +goose Up
-- +goose StatementBegin
-- A member's position in a workspace ("Designer", "Head of sales"), like
-- their workspace names: it belongs to the membership. Plain text on one
-- line, trimmed, never empty (NULL instead).
ALTER TABLE users_workspaces ADD COLUMN IF NOT EXISTS position VARCHAR(100) NULL;

ALTER TABLE users_workspaces
    ADD CONSTRAINT users_workspaces_position_check
        CHECK (position IS NULL OR (position <> '' AND position = btrim(position) AND position !~ '[\r\n]'));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE users_workspaces DROP CONSTRAINT IF EXISTS users_workspaces_position_check;
ALTER TABLE users_workspaces DROP COLUMN IF EXISTS position;
-- +goose StatementEnd
