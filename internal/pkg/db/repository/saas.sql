-- name: InsertSaaSToken :execrows
--
-- Records a SaaS token's id until it expires: no row is inserted when it
-- was already used (a replay). The expired ids are dropped on the way.
--
WITH expired AS (
    DELETE FROM saas_tokens WHERE expires_at < NOW()
)
INSERT INTO saas_tokens (jti, expires_at)
VALUES (sqlc.arg(jti)::TEXT, sqlc.arg(expires_at)::TIMESTAMPTZ)
ON CONFLICT DO NOTHING;

-- name: SelectSaaSWorkspacesUsage :many
--
-- What each managed workspace in use uses (only `workspace` when given), counted as the quotas of its
-- plan count it:
--   seats         active members (CountActiveWorkspaceMembers)
--   storage_bytes ready files and reserved uploads (SumWorkspaceFileBytes)
--   messages      chat messages (SumWorkspaceChatMessages)
--   projects      projects (CountProjectsInWorkspace)
--   documents     pages, trashed ones included (CountWorkspaceDocuments)
--   call_seconds  call time since `since`, the month's start, ongoing
--                 calls until `now` (SelectWorkspaceCallUsage)
--
SELECT
    w.id,
    w.external_id::TEXT AS external_id,
    w.state,
    p.external_id AS plan_external_id,
    (SELECT COUNT(1) FROM users_workspaces uw
     WHERE uw.workspace = w.id AND uw.active IS TRUE)::BIGINT AS seats,
    (SELECT COALESCE(SUM(CASE WHEN f.status = 'ready' THEN f.size_bytes ELSE f.declared_bytes END), 0)
     FROM files f WHERE f.workspace = w.id)::BIGINT AS storage_bytes,
    (SELECT COALESCE(SUM(c.messages_count), 0) FROM chats c WHERE c.workspace = w.id)::BIGINT AS messages,
    (SELECT COUNT(1) FROM projects pr WHERE pr.workspace = w.id)::BIGINT AS projects,
    (SELECT COUNT(1) FROM documents d WHERE d.workspace = w.id AND d.profile = 'page')::BIGINT AS documents,
    (SELECT COALESCE(SUM(EXTRACT(EPOCH FROM (
        COALESCE(cc.ended_at, sqlc.arg(now)::TIMESTAMPTZ) - GREATEST(cc.started_at, sqlc.arg(since)::TIMESTAMPTZ)
    ))), 0)
     FROM chats_calls cc
     WHERE cc.workspace = w.id
       AND (cc.ended_at IS NULL OR cc.ended_at > sqlc.arg(since)::TIMESTAMPTZ))::BIGINT AS call_seconds
FROM workspaces w
  LEFT JOIN workspaces_plans wp ON wp.workspace = w.id
  LEFT JOIN plans p ON p.id = wp.plan
WHERE w.external_id IS NOT NULL
  AND w.deleted_at IS NULL
  AND (sqlc.narg(workspace)::UUID IS NULL OR w.id = sqlc.narg(workspace)::UUID)
ORDER BY w.external_id;

-- name: SelectSaaSWorkspaceFeaturesUse :one
--
-- What a workspace has of the plan features that aren't only settings: the
-- sign-in connections turned on, and the integrations in place (as
-- CountIntegrations).
--
SELECT
    (SELECT COUNT(1) FROM workspace_sso_connections c
     WHERE c.workspace = sqlc.arg(workspace)::UUID AND c.enabled)::BIGINT AS sso_connections,
    (SELECT COUNT(1) FROM integrations i
     WHERE i.workspace = sqlc.arg(workspace)::UUID AND i.removed_at IS NULL)::BIGINT AS integrations;

-- name: SelectSaaSInstanceUsage :one
--
-- Totals of the instance, managed workspaces or not: the bytes its
-- storages hold, its accounts, those with a session used since
-- `active_since`, the call time since `since` (as in
-- SelectSaaSWorkspacesUsage) and its workspaces in use by state.
--
SELECT
    (SELECT COALESCE(SUM(s.used_bytes), 0) FROM storages s)::BIGINT AS storage_bytes,
    (SELECT COUNT(1) FROM users)::BIGINT AS users,
    (SELECT COUNT(DISTINCT se."user") FROM sessions se
     WHERE se.updated >= sqlc.arg(active_since)::TIMESTAMPTZ)::BIGINT AS active_users,
    (SELECT COALESCE(SUM(EXTRACT(EPOCH FROM (
        COALESCE(cc.ended_at, sqlc.arg(now)::TIMESTAMPTZ) - GREATEST(cc.started_at, sqlc.arg(since)::TIMESTAMPTZ)
    ))), 0)
     FROM chats_calls cc
     WHERE cc.ended_at IS NULL OR cc.ended_at > sqlc.arg(since)::TIMESTAMPTZ)::BIGINT AS call_seconds,
    (SELECT COUNT(1) FROM workspaces w WHERE w.deleted_at IS NULL AND w.state = 'active')::BIGINT AS workspaces_active,
    (SELECT COUNT(1) FROM workspaces w WHERE w.deleted_at IS NULL AND w.state = 'read_only')::BIGINT AS workspaces_read_only,
    (SELECT COUNT(1) FROM workspaces w WHERE w.deleted_at IS NULL AND w.state = 'locked')::BIGINT AS workspaces_locked,
    (SELECT COUNT(1) FROM workspaces w WHERE w.deleted_at IS NOT NULL)::BIGINT AS workspaces_deleted;
