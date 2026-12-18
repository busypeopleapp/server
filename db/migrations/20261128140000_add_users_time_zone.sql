-- +goose Up
-- +goose StatementBegin

-- A user's IANA time zone (internal/pkg/users/README.md); NULL means "use
-- the device's zone".
ALTER TABLE users ADD COLUMN IF NOT EXISTS time_zone TEXT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE users DROP COLUMN IF EXISTS time_zone;
-- +goose StatementEnd
