-- name: InsertAdminLog :one
INSERT INTO admin_logs
(
    "action",      -- $1
    subject_type,  -- $2
    subject_id,    -- $3
    metadata,      -- $4
    "admin",       -- nullable
    request_id,    -- nullable
    ip_address     -- nullable
)
VALUES ($1, $2, $3, $4, sqlc.narg(admin), sqlc.narg(request_id), sqlc.narg(ip_address))
RETURNING *;

-- name: SelectAdminLogs :many
--
-- Optional filters (all nullable — NULL means "no filter"):
--   @admin:        filter by acting admin user ID
--   @action:       filter by action type
--   @subject_type: filter by subject type
--   @subject_id:   filter by subject ID (exact match)
--   @from:         only entries created on or after this time
--   @to:           only entries created strictly before this time
--
-- Indexes used:
--   admin_logs_subject_idx     when (subject_type, subject_id) filters are set
--   admin_logs_admin_idx       when @admin is set
--   admin_logs_created_at_idx  for default ordering and @from/@to
--
SELECT a.*, COUNT(1) OVER() AS full_count
FROM admin_logs a
WHERE
    (sqlc.narg('admin')::UUID IS NULL OR a."admin" = sqlc.narg('admin')::UUID)
    AND (sqlc.narg('action')::admin_log_action IS NULL OR a."action" = sqlc.narg('action')::admin_log_action)
    AND (sqlc.narg('subject_type')::admin_log_subject_type IS NULL OR a.subject_type = sqlc.narg('subject_type')::admin_log_subject_type)
    AND (sqlc.narg('subject_id')::TEXT IS NULL OR a.subject_id = sqlc.narg('subject_id')::TEXT)
    AND (sqlc.narg('from')::TIMESTAMPTZ IS NULL OR a.created_at >= sqlc.narg('from')::TIMESTAMPTZ)
    AND (sqlc.narg('to')::TIMESTAMPTZ IS NULL OR a.created_at < sqlc.narg('to')::TIMESTAMPTZ)
ORDER BY a.created_at DESC, a.id DESC
LIMIT $1 OFFSET $2;

-- name: DeleteAdminLogsBefore :execrows
DELETE FROM admin_logs WHERE created_at < $1;
