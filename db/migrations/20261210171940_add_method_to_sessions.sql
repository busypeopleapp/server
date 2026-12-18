-- +goose Up
-- +goose StatementBegin
-- How the session was signed in: password today, then social providers
-- (google, ...) and enterprise connections (oidc:<id>, saml:<id>, ldap:<id>).
-- A workspace refuses a session whose method it no longer allows.
ALTER TABLE "sessions" ADD COLUMN IF NOT EXISTS method TEXT NOT NULL DEFAULT 'password';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE "sessions" DROP COLUMN IF EXISTS method;
-- +goose StatementEnd
