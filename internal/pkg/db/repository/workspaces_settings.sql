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

-- name: InsertWorkspaceSetting :one
--
-- Sets a setting the workspace never set, and answers the value stored:
-- another one, not inserted, when it had one. The conflict locks the row,
-- so that two calls at once insert it once.
--
INSERT INTO workspaces_settings AS s (workspace, "key", "value")
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(key)::TEXT, sqlc.arg(value)::TEXT)
ON CONFLICT (workspace, "key") DO UPDATE SET "value" = s."value"
RETURNING s."value", (s.xmax = 0)::BOOLEAN AS inserted;

-- name: DeleteWorkspaceSetting :exec
--
-- Back to the default value.
--
DELETE FROM workspaces_settings WHERE workspace = sqlc.arg(workspace)::UUID AND "key" = sqlc.arg(key)::TEXT;
