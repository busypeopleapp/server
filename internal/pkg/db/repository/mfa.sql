-- name: InsertMFAFactor :one
INSERT INTO user_mfa_factors
("user", kind, name, totp_secret, totp_last_step)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: InsertMFAFactorWebAuthn :one
INSERT INTO user_mfa_factors
("user", kind, name, webauthn_credential_id, webauthn_credential)
VALUES (@user_id, 'webauthn', @name, @credential_id, @credential)
RETURNING *;

-- name: UseMFAFactorWebAuthn :execrows
--
-- Stores a security key's credential record after a use: its sign count
-- moves on.
--
UPDATE user_mfa_factors SET
    webauthn_credential = @credential,
    last_used = NOW()
WHERE id = @id AND kind = 'webauthn';

-- name: SelectMFAFactorsByUser :many
SELECT * FROM user_mfa_factors WHERE "user" = $1 ORDER BY created, id;

-- name: CountMFAFactorsByUser :one
SELECT COUNT(1)::BIGINT FROM user_mfa_factors WHERE "user" = $1;

-- name: UseMFAFactorTOTPStep :execrows
--
-- Accepts a TOTP code's time step once: a step at or before the last one
-- accepted matches no row, so a code cannot be replayed.
--
UPDATE user_mfa_factors SET
    totp_last_step = @step,
    last_used = NOW()
WHERE id = @id AND totp_last_step < @step;

-- name: DeleteMFAFactor :many
DELETE FROM user_mfa_factors WHERE id = $1 AND "user" = $2
RETURNING name;

-- name: DeleteMFAFactorsByUser :execrows
DELETE FROM user_mfa_factors WHERE "user" = $1;

-- name: InsertRecoveryCodes :exec
INSERT INTO user_recovery_codes ("user", code_hash)
SELECT @user_id::UUID, UNNEST(@hashes::TEXT[]);

-- name: UseRecoveryCode :execrows
UPDATE user_recovery_codes SET used_at = NOW()
WHERE "user" = $1 AND code_hash = $2 AND used_at IS NULL;

-- name: CountRecoveryCodesLeft :one
SELECT COUNT(1)::BIGINT FROM user_recovery_codes WHERE "user" = $1 AND used_at IS NULL;

-- name: DeleteRecoveryCodesByUser :exec
DELETE FROM user_recovery_codes WHERE "user" = $1;

-- name: InsertTrustedBrowser :one
INSERT INTO user_trusted_browsers ("user", workspace, token_hash, user_agent)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: SelectTrustedBrowserByToken :one
SELECT * FROM user_trusted_browsers WHERE token_hash = $1;

-- name: RotateTrustedBrowser :execrows
--
-- Gives a trusted browser a new token, at its use: the old token stops
-- working.
--
UPDATE user_trusted_browsers SET
    token_hash = @new_hash,
    last_used = NOW()
WHERE id = @id AND token_hash = @old_hash;

-- name: SelectTrustedBrowsersByUser :many
SELECT * FROM user_trusted_browsers WHERE "user" = $1 ORDER BY last_used DESC, id;

-- name: DeleteTrustedBrowser :execrows
DELETE FROM user_trusted_browsers WHERE id = $1 AND "user" = $2;

-- name: DeleteTrustedBrowsersByUser :exec
DELETE FROM user_trusted_browsers WHERE "user" = $1;
