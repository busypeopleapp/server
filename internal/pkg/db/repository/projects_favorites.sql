-- Members' favorite projects. A favorite only counts while the user is a
-- member of the project (see the projects_members view).

-- name: LockProjectForFavorite :one
--
-- Locks a project against a concurrent archiving or move to another group
-- while one of its favorites changes, and reads what the change checks.
--
SELECT workspace, project_group, archived_at FROM projects WHERE id = sqlc.arg(id)::UUID FOR SHARE;

-- name: LockUserProjectFavorites :exec
--
-- Serializes the new favorites of a user, so that two at once cannot pass
-- the limit. Taken after the project's lock.
--
SELECT pg_advisory_xact_lock(hashtextextended('projects_favorites:' || sqlc.arg(user_id)::UUID::TEXT, 0));

-- name: SelectProjectFavoriteRoom :one
--
-- Whether @project is already a favorite of the user, and how many other
-- favorites they have in @group_id, or among the projects of the workspace
-- in no group when NULL.
--
SELECT
    COUNT(1) FILTER (WHERE f.project = sqlc.arg(project)::UUID) > 0 AS favorite,
    COUNT(1) FILTER (WHERE f.project <> sqlc.arg(project)::UUID) AS others
FROM projects_favorites f
JOIN projects p ON p.id = f.project
JOIN projects_members pm ON pm.project = f.project AND pm."user" = f."user"
WHERE f."user" = sqlc.arg(user_id)::UUID
  AND p.workspace = sqlc.arg(workspace)::UUID
  AND p.project_group IS NOT DISTINCT FROM sqlc.narg(group_id)::UUID;

-- name: InsertProjectFavorite :execrows
INSERT INTO projects_favorites ("user", project)
VALUES (sqlc.arg(user_id)::UUID, sqlc.arg(project)::UUID)
ON CONFLICT DO NOTHING;

-- name: DeleteProjectFavorite :execrows
DELETE FROM projects_favorites
WHERE "user" = sqlc.arg(user_id)::UUID AND project = sqlc.arg(project)::UUID;

-- name: DeleteProjectFavorites :exec
DELETE FROM projects_favorites WHERE project = sqlc.arg(project)::UUID;

-- name: SelectProjectsFavoriteActivity :many
--
-- For each of these projects, whether it is a favorite of the user, and when
-- it was last active: its latest activity, else its last change, as
-- SelectProjectsPulse gives it.
--
SELECT
    p.id,
    EXISTS (
        SELECT 1 FROM projects_favorites f
        WHERE f.project = p.id AND f."user" = sqlc.arg(user_id)::UUID
    ) AS favorite,
    GREATEST(p.updated_at, COALESCE((SELECT MAX(a.created_at) FROM projects_activities a WHERE a.project = p.id),
                                    p.updated_at))::TIMESTAMPTZ AS active_at
FROM projects p
WHERE p.id = ANY(sqlc.arg(ids)::UUID[]);
