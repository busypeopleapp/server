-- name: SelectSessionByID :one
SELECT * FROM sessions WHERE id = $1;

-- name: InsertSession :one
--
-- authenticated_at is when the user last proved who they are: now for a
-- sign-in, the browser's for an app session it hands over. device_name is
-- the device's name as its app gave it, null when none.
--
INSERT INTO sessions
("user", expiration, long, workspace, method, mfa, restricted,
 client_kind, client_version, user_agent, ip, country, region, city, authenticated_at, device_name)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
RETURNING *;

-- name: UpdateSessionMFAPassed :one
--
-- The session passed a second factor now: it counts as a recent sign-in,
-- and an enrollment restriction is lifted.
--
UPDATE sessions SET
    mfa = TRUE,
    restricted = NULL,
    authenticated_at = NOW(),
    updated = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdateSessionName :one
--
-- Names an active session, or clears its name with null.
--
UPDATE sessions SET
    name = sqlc.narg(name),
    updated = NOW()
WHERE id = $1 AND expiration > NOW()
RETURNING *;

-- name: UpdateSessionReauthenticated :one
--
-- The user proved who they are again: the session counts as a recent
-- sign-in.
--
UPDATE sessions SET
    authenticated_at = NOW(),
    updated = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdateSessionAuthenticatedAt :one
--
-- The user proved who they are at a given time, elsewhere (a browser that
-- handed its confirmation to an app): the session counts as a recent
-- sign-in from then, never earlier than it already did.
--
UPDATE sessions SET
    authenticated_at = GREATEST(authenticated_at, sqlc.arg(authenticated_at)::TIMESTAMPTZ),
    updated = NOW()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: UpdateSession :one
--
-- A refresh: the session was used now. A device_name replaces the one
-- kept (the user renamed their device); null leaves it as it is.
--
UPDATE sessions SET
    expiration = COALESCE(sqlc.narg(expiration)::TIMESTAMPTZ, expiration),
    long = COALESCE(sqlc.narg(long)::BOOLEAN, long),
    device_name = COALESCE(sqlc.narg(device_name)::TEXT, device_name),
    updated = NOW(),
    last_used_at = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdateSessionEnded :one
--
-- Ends a session now, with why. The cleaner deletes it an hour later: until
-- then its device is told the reason.
--
UPDATE sessions SET
    expiration = NOW(),
    end_reason = sqlc.arg(end_reason)::TEXT,
    updated = NOW()
WHERE id = $1 AND expiration > NOW()
RETURNING id, "user";

-- name: UpdateSessionEndedForUser :one
--
-- Ends one active session of a user: none when it is another user's.
--
UPDATE sessions SET
    expiration = NOW(),
    end_reason = sqlc.arg(end_reason)::TEXT,
    updated = NOW()
WHERE id = $1 AND "user" = $2 AND expiration > NOW()
RETURNING id;

-- name: UpdateSessionsEndedForUser :many
--
-- Ends every active session of a user but `keep` (none kept when null),
-- only those of `workspace` when it is not null.
--
UPDATE sessions SET
    expiration = NOW(),
    end_reason = sqlc.arg(end_reason)::TEXT,
    updated = NOW()
WHERE "user" = $1
    AND expiration > NOW()
    AND (sqlc.narg(keep)::UUID IS NULL OR id <> sqlc.narg(keep)::UUID)
    AND (sqlc.narg(workspace)::UUID IS NULL OR workspace = sqlc.narg(workspace)::UUID)
RETURNING id;

-- name: SelectSessionsActiveByUser :many
--
-- A page of the active sessions of a user, in every workspace and outside
-- any, with their workspace's name and slug: `current` first, then the most
-- recently used, the id last so pages follow each other.
--
SELECT
    sqlc.embed(s),
    w.name AS workspace_name,
    w.slug AS workspace_slug
FROM sessions s
LEFT JOIN workspaces w ON w.id = s.workspace
WHERE s."user" = $1 AND s.expiration > NOW()
ORDER BY (s.id = sqlc.arg(current)::UUID) DESC, s.last_used_at DESC, s.created DESC, s.id
LIMIT sqlc.arg(lim)::INTEGER OFFSET sqlc.arg(off)::INTEGER;

-- name: CountSessionsActiveByUser :one
--
-- How many active sessions a user has, in every workspace and outside any.
--
SELECT COUNT(*) FROM sessions WHERE "user" = $1 AND expiration > NOW();

-- name: DeleteSessionsExpired :one
WITH deleted AS (
    DELETE FROM sessions WHERE id IN (
        SELECT id FROM sessions
        WHERE expiration < NOW() - INTERVAL '1 HOUR'
        LIMIT $1
        FOR UPDATE
    )
    RETURNING id
) SELECT count(*) FROM deleted;

-- name: DeleteSessionsUser :exec
DELETE FROM sessions WHERE "user" = $1 ;

-- name: SelectSessionsActiveCount :one
--
-- How many sessions are not expired, for metrics.
--
SELECT COUNT(1)::BIGINT FROM sessions WHERE expiration > NOW();
