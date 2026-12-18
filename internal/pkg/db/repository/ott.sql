-- name: SelectOTT :one
SELECT * FROM otts WHERE id = $1;

-- name: InsertOTT :one
INSERT INTO otts ("user", usage, expires_at) VALUES ($1, $2, $3) RETURNING *;

-- name: SelectValidOTT :one
--
-- The unused, unexpired token of a user for a usage that expires last.
--
SELECT * FROM otts
WHERE "user" = $1 AND usage = $2 AND used_at IS NULL AND expires_at > NOW()
ORDER BY expires_at DESC
LIMIT 1;

-- name: UpdateOTTUsed :exec
UPDATE otts SET used_at = NOW() WHERE id = $1;

-- name: DeleteOTTsExpired :one
WITH deleted AS (
    DELETE FROM otts WHERE id IN (
        SELECT id FROM otts
        WHERE
          expires_at < NOW() - INTERVAL '1 HOUR'
          OR
          used_at IS NOT NULL
        LIMIT $1
        FOR UPDATE
    )
    RETURNING id
) SELECT count(*) FROM deleted;
