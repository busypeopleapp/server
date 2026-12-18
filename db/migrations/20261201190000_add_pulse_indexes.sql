-- +goose Up
-- +goose StatementBegin
-- Pulse's workspace activity (internal/pkg/pulse), read newest first: the
-- pages created, and the members who joined.
CREATE INDEX IF NOT EXISTS documents_workspace_pages_created_index ON documents (workspace, created_at DESC)
    WHERE profile = 'page' AND trashed_at IS NULL;
CREATE INDEX IF NOT EXISTS users_workspaces_workspace_added_index ON users_workspaces (workspace, added_on DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS users_workspaces_workspace_added_index;
DROP INDEX IF EXISTS documents_workspace_pages_created_index;
-- +goose StatementEnd
