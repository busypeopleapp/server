-- +goose Up
--
-- Keeps the choice of the admins who turned integrations off. Off being the
-- default, turning them off removed the setting, as if nobody had ever set
-- it; it is now stored, so that a SaaS does not turn them on again. The
-- choice is read from the admin log: the latest change of the setting is a
-- removal (an empty value). The changes a plan makes have a reason, and
-- leave the setting as it is.
--
INSERT INTO workspaces_settings (workspace, "key", "value", updated_at, updated_by)
SELECT w.id, 'integrations.enabled', 'false', l.created_at, l.admin
FROM (
    SELECT DISTINCT ON (subject_id) subject_id, admin, created_at, metadata ->> 'value' AS "value"
    FROM admin_logs
    WHERE subject_type = 'workspace'
      AND metadata ->> 'setting' = 'integrations.enabled'
      AND NOT metadata ? 'reason'
    ORDER BY subject_id, created_at DESC, id DESC
) l
JOIN workspaces w ON w.id::TEXT = l.subject_id
WHERE l."value" = ''
ON CONFLICT (workspace, "key") DO NOTHING;

-- +goose Down
--
-- Off is the default again: not stored.
--
DELETE FROM workspaces_settings WHERE "key" = 'integrations.enabled' AND "value" = 'false';
