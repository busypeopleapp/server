-- +goose Up
-- +goose StatementBegin

-- Second factors of a user, checked after the password: `kind` is `totp`
-- (an authenticator app) for now, `webauthn` later. `totp_secret` is
-- encrypted like sensitive settings (SETTINGS_KEY); `totp_last_step` is
-- the last time step accepted, so that a code works only once. See
-- internal/pkg/mfa/README.md.
CREATE TABLE IF NOT EXISTS user_mfa_factors
(
    id             UUID        NOT NULL DEFAULT uuidv7(),
    "user"         UUID        NOT NULL,
    kind           TEXT        NOT NULL,
    name           TEXT        NOT NULL,
    totp_secret    TEXT        NULL,
    totp_last_step BIGINT      NOT NULL DEFAULT 0,
    created        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used      TIMESTAMPTZ NULL
);

ALTER TABLE user_mfa_factors ADD CONSTRAINT user_mfa_factors_pk PRIMARY KEY (id);
ALTER TABLE user_mfa_factors
    ADD CONSTRAINT user_mfa_factors_kind_check
        CHECK (kind IN ('totp', 'webauthn'));
ALTER TABLE user_mfa_factors
    ADD CONSTRAINT user_mfa_factors_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
CREATE INDEX user_mfa_factors_user_idx ON user_mfa_factors ("user");

-- Single-use recovery codes of a user, stored hashed (SHA-256): a new set
-- replaces the old one.
CREATE TABLE IF NOT EXISTS user_recovery_codes
(
    id        UUID        NOT NULL DEFAULT uuidv7(),
    "user"    UUID        NOT NULL,
    code_hash TEXT        NOT NULL,
    used_at   TIMESTAMPTZ NULL
);

ALTER TABLE user_recovery_codes ADD CONSTRAINT user_recovery_codes_pk PRIMARY KEY (id);
ALTER TABLE user_recovery_codes
    ADD CONSTRAINT user_recovery_codes_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
CREATE INDEX user_recovery_codes_user_idx ON user_recovery_codes ("user");

-- Browsers a user trusted in a workspace after passing a second factor:
-- the web app sends their device token with the sign-in, which then skips
-- the second factor until `created` plus the workspace's trust days. The
-- token is stored hashed (SHA-256) and changes at each use.
CREATE TABLE IF NOT EXISTS user_trusted_browsers
(
    id         UUID        NOT NULL DEFAULT uuidv7(),
    "user"     UUID        NOT NULL,
    workspace  UUID        NOT NULL,
    token_hash TEXT        NOT NULL,
    user_agent TEXT        NOT NULL DEFAULT '',
    created    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE user_trusted_browsers ADD CONSTRAINT user_trusted_browsers_pk PRIMARY KEY (id);
ALTER TABLE user_trusted_browsers
    ADD CONSTRAINT user_trusted_browsers_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE user_trusted_browsers
    ADD CONSTRAINT user_trusted_browsers_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
CREATE UNIQUE INDEX user_trusted_browsers_token_idx ON user_trusted_browsers (token_hash);
CREATE INDEX user_trusted_browsers_user_idx ON user_trusted_browsers ("user");

-- `mfa`: whether the session passed a second factor. `restricted`:
-- `mfa_enrollment` for a session that only reaches the enrollment routes,
-- opened in a workspace that requires a second factor by a user who has
-- none yet. `authenticated_at`: when the user last proved who they are (the
-- sign-in, or a re-authentication); a refresh keeps it.
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS mfa BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS restricted TEXT NULL;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS authenticated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();
UPDATE sessions SET authenticated_at = created;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE sessions DROP COLUMN IF EXISTS authenticated_at;
ALTER TABLE sessions DROP COLUMN IF EXISTS restricted;
ALTER TABLE sessions DROP COLUMN IF EXISTS mfa;
DROP TABLE IF EXISTS user_trusted_browsers;
DROP TABLE IF EXISTS user_recovery_codes;
DROP TABLE IF EXISTS user_mfa_factors;
-- +goose StatementEnd
