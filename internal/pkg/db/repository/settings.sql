-- name: SelectSetting :one
SELECT * FROM settings WHERE "key" = $1;

-- name: SelectSettings :many
SELECT * FROM settings WHERE "key" = ANY (sqlc.arg(keys)::text[]);

-- name: DeleteSetting :exec
DELETE FROM settings WHERE "key" = $1;

-- name: UpsertSetting :exec
INSERT INTO settings ("key", "value", "type", updated_at)
VALUES ($1, $2, $3, NOW())
ON CONFLICT("key") DO UPDATE SET
    "type" = EXCLUDED."type",
    "value" = EXCLUDED."value",
    updated_at = NOW();
