-- +goose Up
-- +goose StatementBegin
-- What a person needs to tell their sessions apart, all from the sign-in:
-- the client that opened it (web, desktop, android, ...) and its version,
-- the browser's user agent, the IP and where it is. last_used_at moves at
-- each refresh. end_reason tells a device why its session ended; the
-- cleaner keeps an ended row one more hour for it.
ALTER TABLE "sessions" ADD COLUMN IF NOT EXISTS client_kind TEXT NOT NULL DEFAULT 'unknown';
ALTER TABLE "sessions" ADD COLUMN IF NOT EXISTS client_version TEXT NULL;
ALTER TABLE "sessions" ADD COLUMN IF NOT EXISTS user_agent TEXT NOT NULL DEFAULT '';
ALTER TABLE "sessions" ADD COLUMN IF NOT EXISTS ip INET NULL;
ALTER TABLE "sessions" ADD COLUMN IF NOT EXISTS country TEXT NULL;
ALTER TABLE "sessions" ADD COLUMN IF NOT EXISTS region TEXT NULL;
ALTER TABLE "sessions" ADD COLUMN IF NOT EXISTS city TEXT NULL;
ALTER TABLE "sessions" ADD COLUMN IF NOT EXISTS last_used_at TIMESTAMPTZ NOT NULL DEFAULT NOW();
ALTER TABLE "sessions" ADD COLUMN IF NOT EXISTS end_reason TEXT NULL;
CREATE INDEX IF NOT EXISTS sessions_user_expiration_idx ON "sessions" ("user", expiration);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS sessions_user_expiration_idx;
ALTER TABLE "sessions" DROP COLUMN IF EXISTS end_reason;
ALTER TABLE "sessions" DROP COLUMN IF EXISTS last_used_at;
ALTER TABLE "sessions" DROP COLUMN IF EXISTS city;
ALTER TABLE "sessions" DROP COLUMN IF EXISTS region;
ALTER TABLE "sessions" DROP COLUMN IF EXISTS country;
ALTER TABLE "sessions" DROP COLUMN IF EXISTS ip;
ALTER TABLE "sessions" DROP COLUMN IF EXISTS user_agent;
ALTER TABLE "sessions" DROP COLUMN IF EXISTS client_version;
ALTER TABLE "sessions" DROP COLUMN IF EXISTS client_kind;
-- +goose StatementEnd
