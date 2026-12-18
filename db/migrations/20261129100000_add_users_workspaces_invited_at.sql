-- +goose Up
-- +goose StatementBegin

-- When the member was last sent an invitation to set their password, to
-- cap resending to one an hour.
ALTER TABLE users_workspaces ADD COLUMN IF NOT EXISTS invited_at TIMESTAMPTZ NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE users_workspaces DROP COLUMN IF EXISTS invited_at;

-- +goose StatementEnd
