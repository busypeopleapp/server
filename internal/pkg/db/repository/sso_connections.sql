-- name: InsertSSOConnection :one
INSERT INTO workspace_sso_connections (workspace, kind, name, config, enabled)
VALUES (@workspace, @kind, @name, @config, @enabled)
RETURNING *;

-- name: SelectSSOConnections :many
SELECT * FROM workspace_sso_connections WHERE workspace = $1 ORDER BY created, id;

-- name: SelectSSOConnection :one
SELECT * FROM workspace_sso_connections WHERE id = $1 AND workspace = $2;

-- name: SelectSSOConnectionByID :one
SELECT * FROM workspace_sso_connections WHERE id = $1;

-- name: CountSSOConnections :one
SELECT COUNT(1)::BIGINT FROM workspace_sso_connections WHERE workspace = $1;

-- name: UpdateSSOConnection :one
UPDATE workspace_sso_connections SET
    name = @name,
    config = @config,
    enabled = @enabled,
    updated = NOW()
WHERE id = @id AND workspace = @workspace
RETURNING *;

-- name: DeleteSSOConnection :execrows
DELETE FROM workspace_sso_connections WHERE id = $1 AND workspace = $2;
