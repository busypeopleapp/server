-- +goose Up
-- +goose StatementBegin
-- The name of the device a session was opened on, as its app gave it in
-- X-BusyPeople-Device ("Julien's MacBook Pro"), for the user to tell two
-- sessions of the same app apart. Only the apps send it; a refresh updates
-- it. The session's own name, the user's label, stays in name.
ALTER TABLE "sessions" ADD COLUMN IF NOT EXISTS device_name TEXT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE "sessions" DROP COLUMN IF EXISTS device_name;
-- +goose StatementEnd
