--
-- Per-workspace settings (`workspaces_settings`): only values that differ
-- from their registered default are stored.
--

-- name: SelectWorkspaceSettings :many
SELECT * FROM workspaces_settings WHERE workspace = $1 ORDER BY "key";

-- name: UpsertWorkspaceSetting :exec
INSERT INTO workspaces_settings (workspace, "key", "value", updated_by)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(key)::TEXT, sqlc.arg(value)::TEXT, sqlc.narg(updated_by)::UUID)
ON CONFLICT (workspace, "key") DO UPDATE SET
    "value"    = EXCLUDED."value",
    updated_at = NOW(),
    updated_by = EXCLUDED.updated_by;

-- name: DeleteWorkspaceSetting :exec
--
-- Back to the default value.
--
DELETE FROM workspaces_settings WHERE workspace = sqlc.arg(workspace)::UUID AND "key" = sqlc.arg(key)::TEXT;
