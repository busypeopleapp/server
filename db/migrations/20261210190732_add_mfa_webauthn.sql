-- +goose Up
-- +goose StatementBegin

-- Security keys and passkeys (`kind` `webauthn`): `webauthn_credential_id`
-- is the credential's id, unique on the instance, and
-- `webauthn_credential` the credential record (public key, sign count,
-- flags, transports) as go-webauthn stores it. See
-- internal/pkg/mfa/README.md.
ALTER TABLE user_mfa_factors ADD COLUMN IF NOT EXISTS webauthn_credential_id BYTEA NULL;
ALTER TABLE user_mfa_factors ADD COLUMN IF NOT EXISTS webauthn_credential JSONB NULL;
CREATE UNIQUE INDEX IF NOT EXISTS user_mfa_factors_webauthn_credential_id_idx
    ON user_mfa_factors (webauthn_credential_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DELETE FROM user_mfa_factors WHERE kind = 'webauthn';
DROP INDEX IF EXISTS user_mfa_factors_webauthn_credential_id_idx;
ALTER TABLE user_mfa_factors DROP COLUMN IF EXISTS webauthn_credential;
ALTER TABLE user_mfa_factors DROP COLUMN IF EXISTS webauthn_credential_id;

-- +goose StatementEnd
