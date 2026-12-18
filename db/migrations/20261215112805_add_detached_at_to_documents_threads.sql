-- +goose Up
-- +goose StatementBegin

-- A page thread whose text or block an edit replaced (an AI app's, through
-- MCP) is detached: it becomes a thread on the whole page, keeping its
-- quote as context, instead of being orphaned (internal/pkg/documents).
ALTER TABLE documents_threads ADD COLUMN IF NOT EXISTS detached_at TIMESTAMPTZ NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE documents_threads DROP COLUMN IF EXISTS detached_at;
-- +goose StatementEnd
