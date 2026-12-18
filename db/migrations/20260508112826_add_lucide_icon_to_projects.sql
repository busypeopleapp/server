-- +goose Up
-- +goose StatementBegin
ALTER TABLE projects ADD COLUMN IF NOT EXISTS lucide_icon VARCHAR(128);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE projects DROP COLUMN IF EXISTS lucide_icon;
-- +goose StatementEnd
