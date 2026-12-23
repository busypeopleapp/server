-- name: UpsertWorkspacePlan :exec
INSERT INTO workspaces_plans (workspace, plan)
VALUES ($1, sqlc.narg(plan))
ON CONFLICT (workspace) DO UPDATE SET
    plan  = EXCLUDED.plan,
    set_on = NOW();

-- name: SelectWorkspacePlan :one
SELECT * FROM workspaces_plans WHERE workspace = $1;

-- name: DeleteWorkspacePlan :exec
DELETE FROM workspaces_plans WHERE workspace = $1;

-- name: SelectWorkspacesByPlan :many
SELECT workspace FROM workspaces_plans WHERE plan = sqlc.arg(plan)::UUID ORDER BY workspace;

-- name: TakePlanOffWorkspaces :many
--
-- Leaves the workspaces that have a plan without any, those deleted and not
-- purged yet included.
--
UPDATE workspaces_plans wp SET plan = NULL, set_on = NOW()
FROM workspaces w
WHERE wp.plan = sqlc.arg(plan)::UUID AND w.id = wp.workspace
RETURNING w.id, w.slug;
