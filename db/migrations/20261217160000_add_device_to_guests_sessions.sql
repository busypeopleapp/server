-- +goose Up
-- +goose StatementBegin

-- Where a guest gave their code from, as on the members' sessions: the
-- browser's user agent, the IP and where it is. Empty on the sessions opened
-- before (internal/pkg/guests/README.md).
ALTER TABLE guests_sessions ADD COLUMN IF NOT EXISTS user_agent TEXT NOT NULL DEFAULT '';
ALTER TABLE guests_sessions ADD COLUMN IF NOT EXISTS ip INET NULL;
ALTER TABLE guests_sessions ADD COLUMN IF NOT EXISTS country TEXT NULL;
ALTER TABLE guests_sessions ADD COLUMN IF NOT EXISTS region TEXT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE guests_sessions DROP COLUMN IF EXISTS region;
ALTER TABLE guests_sessions DROP COLUMN IF EXISTS country;
ALTER TABLE guests_sessions DROP COLUMN IF EXISTS ip;
ALTER TABLE guests_sessions DROP COLUMN IF EXISTS user_agent;
-- +goose StatementEnd
