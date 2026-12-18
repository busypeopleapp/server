-- +goose Up
-- +goose StatementBegin

-- Whether those who answer a poll can add options to it.
ALTER TABLE chats_polls ADD COLUMN IF NOT EXISTS open_options BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE chats_polls DROP COLUMN IF EXISTS open_options;
-- +goose StatementEnd
