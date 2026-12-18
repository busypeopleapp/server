-- name: InsertAuthIdentity :one
INSERT INTO auth_identities ("user", provider, subject, email, connection, refresh_token, last_used)
VALUES (@user_id, @provider, @subject, @email, sqlc.narg('connection'), sqlc.narg('refresh_token'), NOW())
RETURNING *;

-- name: SelectAuthIdentityBySubject :one
SELECT * FROM auth_identities WHERE provider = $1 AND subject = $2;

-- name: SelectAuthIdentityByUserProvider :one
SELECT * FROM auth_identities WHERE "user" = $1 AND provider = $2;

-- name: SetAuthIdentityRefreshToken :exec
UPDATE auth_identities SET refresh_token = $2 WHERE id = $1;

-- name: SelectAuthIdentitiesByUser :many
SELECT * FROM auth_identities WHERE "user" = $1 ORDER BY created, id;

-- name: CountAuthIdentitiesByUser :one
SELECT COUNT(1)::BIGINT FROM auth_identities WHERE "user" = $1;

-- name: UseAuthIdentity :execrows
--
-- Records a sign-in with an identity, the email the provider gave this
-- time, and its new refresh token when it gave one.
--
UPDATE auth_identities SET
    email = @email,
    refresh_token = COALESCE(sqlc.narg('refresh_token'), refresh_token),
    last_used = NOW()
WHERE id = @id;

-- name: DeleteAuthIdentity :many
DELETE FROM auth_identities WHERE id = $1 AND "user" = $2
RETURNING provider;
