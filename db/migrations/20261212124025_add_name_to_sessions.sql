-- +goose Up
-- +goose StatementBegin
-- The name a user gives one of their sessions, to tell it apart in their
-- sessions list ("Work laptop"); null when they gave none.
ALTER TABLE "sessions" ADD COLUMN IF NOT EXISTS name TEXT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE "sessions" DROP COLUMN IF EXISTS name;
-- +goose StatementEnd
