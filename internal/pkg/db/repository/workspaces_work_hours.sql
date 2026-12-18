--
-- Working hours of workspaces (`workspaces_work_hours`,
-- `workspaces_work_hours_ranges`, `workspaces_work_hours_exempt`). See
-- internal/pkg/workhours/README.md
--

-- name: HasWorkHours :one
--
-- Whether a workspace set its own schedule.
--
SELECT EXISTS (SELECT 1 FROM workspaces_work_hours WHERE workspace = sqlc.arg(workspace)::UUID);

-- name: SelectWorkHoursRanges :many
SELECT * FROM workspaces_work_hours_ranges
WHERE workspace = sqlc.arg(workspace)::UUID
ORDER BY day, starts_at;

-- name: UpsertWorkHours :exec
INSERT INTO workspaces_work_hours (workspace, updated_by)
VALUES (sqlc.arg(workspace)::UUID, sqlc.narg(updated_by)::UUID)
ON CONFLICT (workspace) DO UPDATE SET updated_at = NOW(), updated_by = EXCLUDED.updated_by;

-- name: DeleteWorkHoursRanges :exec
DELETE FROM workspaces_work_hours_ranges WHERE workspace = sqlc.arg(workspace)::UUID;

-- name: InsertWorkHoursRange :exec
INSERT INTO workspaces_work_hours_ranges (workspace, day, starts_at, ends_at)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(day)::SMALLINT, sqlc.arg(starts_at)::TIME, sqlc.arg(ends_at)::TIME);

-- name: SelectWorkHoursExempt :many
SELECT "user" FROM workspaces_work_hours_exempt WHERE workspace = sqlc.arg(workspace)::UUID ORDER BY "user";

-- name: ReplaceWorkHoursExempt :exec
--
-- Makes `users` the exempt members of a workspace.
--
WITH dropped AS (
    DELETE FROM workspaces_work_hours_exempt d
    WHERE d.workspace = sqlc.arg(workspace)::UUID AND NOT (d."user" = ANY(sqlc.arg(users)::UUID[]))
)
INSERT INTO workspaces_work_hours_exempt (workspace, "user")
SELECT sqlc.arg(workspace)::UUID, u FROM UNNEST(sqlc.arg(users)::UUID[]) AS u
ON CONFLICT (workspace, "user") DO NOTHING;
