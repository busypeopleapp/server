-- name: InsertIntegration :one
INSERT INTO integrations (workspace, bot, manifest_url, handle, manifest, manifest_digest, added_by)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(bot)::UUID,
    sqlc.arg(manifest_url)::TEXT,
    sqlc.arg(handle)::TEXT,
    sqlc.arg(manifest)::JSONB,
    sqlc.arg(manifest_digest)::TEXT,
    sqlc.narg(added_by)::UUID
)
RETURNING *;

-- name: ReactivateIntegration :one
--
-- Adds a removed integration again: same row and bot, the manifest just
-- approved, a handle free again, no secret until the setup runs.
--
UPDATE integrations SET
    handle              = sqlc.arg(handle)::TEXT,
    manifest            = sqlc.arg(manifest)::JSONB,
    manifest_digest     = sqlc.arg(manifest_digest)::TEXT,
    pending_manifest    = NULL,
    pending_digest      = NULL,
    state               = 'setup_pending',
    secret_hash         = NULL,
    manifest_fetched_at = NOW(),
    manifest_warning    = NULL,
    manifest_warning_at = NULL,
    added_by            = sqlc.narg(added_by)::UUID,
    added_at            = NOW(),
    removed_at          = NULL,
    updated_at          = NOW()
WHERE id = sqlc.arg(id)::UUID AND removed_at IS NOT NULL
RETURNING *;

-- name: SelectIntegration :one
--
-- An integration of a workspace, removed ones included.
--
SELECT * FROM integrations
WHERE id = sqlc.arg(id)::UUID AND workspace = sqlc.arg(workspace)::UUID;

-- name: SelectIntegrationByID :one
SELECT * FROM integrations WHERE id = $1;

-- name: SelectIntegrationForUpdate :one
SELECT * FROM integrations
WHERE id = sqlc.arg(id)::UUID AND workspace = sqlc.arg(workspace)::UUID
FOR UPDATE;

-- name: SelectIntegrationByManifestURL :one
--
-- The integration a manifest URL was added as in a workspace, removed
-- or not.
--
SELECT * FROM integrations
WHERE workspace = sqlc.arg(workspace)::UUID AND manifest_url = sqlc.arg(manifest_url)::TEXT;

-- name: SelectIntegrations :many
--
-- The integrations in place in a workspace, oldest first.
--
SELECT * FROM integrations
WHERE workspace = $1 AND removed_at IS NULL
ORDER BY added_at ASC, id ASC;

-- name: CountIntegrations :one
SELECT COUNT(1) FROM integrations WHERE workspace = $1 AND removed_at IS NULL;

-- name: SelectIntegrationsByBots :many
--
-- The integrations of some bots of a workspace, removed ones included,
-- for the members routes.
--
SELECT * FROM integrations
WHERE workspace = sqlc.arg(workspace)::UUID AND bot = ANY(sqlc.arg(bots)::UUID[]);

-- name: SelectIntegrationHandles :many
--
-- The handles of the integrations in place in the workspace, other than
-- `other_than`, equal to `base` or starting with "base-": the ones a new
-- handle must avoid.
--
SELECT handle FROM integrations
WHERE workspace = sqlc.arg(workspace)::UUID
  AND removed_at IS NULL
  AND id <> sqlc.arg(other_than)::UUID
  AND (handle = sqlc.arg(base)::TEXT OR handle LIKE sqlc.arg(base)::TEXT || '-%');

-- name: SetIntegrationManifest :one
--
-- Applies a manifest: the approved one, and the handle derived from its
-- name. Clears the manifest waiting for approval when `clear_pending`.
--
UPDATE integrations SET
    manifest            = sqlc.arg(manifest)::JSONB,
    manifest_digest     = sqlc.arg(manifest_digest)::TEXT,
    handle              = sqlc.arg(handle)::TEXT,
    pending_manifest    = CASE WHEN sqlc.arg(clear_pending)::BOOLEAN THEN NULL ELSE pending_manifest END,
    pending_digest      = CASE WHEN sqlc.arg(clear_pending)::BOOLEAN THEN NULL ELSE pending_digest END,
    updated_at          = NOW()
WHERE id = sqlc.arg(id)::UUID
RETURNING *;

-- name: SetIntegrationPending :one
--
-- Keeps a manifest asking for more scopes or events until an admin
-- approves it; NULLs clear it.
--
UPDATE integrations SET
    pending_manifest = sqlc.narg(pending_manifest)::JSONB,
    pending_digest   = sqlc.narg(pending_digest)::TEXT,
    updated_at       = NOW()
WHERE id = sqlc.arg(id)::UUID
RETURNING *;

-- name: SetIntegrationFetched :one
--
-- Records a fetch of the manifest, and its warning (NULL when it went
-- well). The warning keeps the time it first appeared.
--
UPDATE integrations SET
    manifest_fetched_at = NOW(),
    manifest_warning    = sqlc.narg(warning)::TEXT,
    manifest_warning_at = CASE
        WHEN sqlc.narg(warning)::TEXT IS NULL THEN NULL
        ELSE COALESCE(manifest_warning_at, NOW()) END,
    updated_at          = NOW()
WHERE id = sqlc.arg(id)::UUID
RETURNING *;

-- name: SetIntegrationLogo :exec
UPDATE integrations SET
    logo        = sqlc.narg(logo)::BYTEA,
    logo_hash   = sqlc.narg(logo_hash)::TEXT,
    logo_source = sqlc.narg(logo_source)::TEXT
WHERE id = sqlc.arg(id)::UUID;

-- name: SelectIntegrationLogo :one
SELECT logo, logo_hash FROM integrations WHERE id = $1;

-- name: ActivateIntegration :one
--
-- The setup exchange: a new secret (its SHA-256), a new generation of
-- the signing secret, and the integration active. Only for one in place.
--
UPDATE integrations SET
    secret_hash       = sqlc.arg(secret_hash)::BYTEA,
    secret_generation = secret_generation + 1,
    state             = 'active',
    updated_at        = NOW()
WHERE id = sqlc.arg(id)::UUID AND removed_at IS NULL
RETURNING *;

-- name: ResetIntegrationSecret :one
--
-- Drops the secret: the integration has to run the setup again.
--
UPDATE integrations SET
    secret_hash = NULL,
    state       = 'setup_pending',
    updated_at  = NOW()
WHERE id = sqlc.arg(id)::UUID AND removed_at IS NULL
RETURNING *;

-- name: RemoveIntegration :one
UPDATE integrations SET
    removed_at       = NOW(),
    secret_hash      = NULL,
    state            = 'setup_pending',
    pending_manifest = NULL,
    pending_digest   = NULL,
    updated_at       = NOW()
WHERE id = sqlc.arg(id)::UUID AND removed_at IS NULL
RETURNING *;

-- name: SelectIntegrationsDue :many
--
-- The integrations in place whose manifest was last fetched before
-- `before`, oldest fetch first.
--
SELECT * FROM integrations
WHERE removed_at IS NULL AND manifest_fetched_at < sqlc.arg(before)::TIMESTAMPTZ
ORDER BY manifest_fetched_at ASC
LIMIT sqlc.arg(max)::INTEGER;

-- name: InsertIntegrationToken :exec
INSERT INTO integrations_tokens (token, integration, expires_at)
VALUES (sqlc.arg(token)::BYTEA, sqlc.arg(integration)::UUID, sqlc.arg(expires_at)::TIMESTAMPTZ);

-- name: SelectIntegrationToken :one
--
-- The integration of an access token still valid, in place.
--
SELECT sqlc.embed(i), t.expires_at AS token_expires_at
FROM integrations_tokens t
  JOIN integrations i ON i.id = t.integration AND i.removed_at IS NULL AND i.state = 'active'
WHERE t.token = sqlc.arg(token)::BYTEA AND t.expires_at > NOW();

-- name: DeleteIntegrationTokens :exec
DELETE FROM integrations_tokens WHERE integration = $1;

-- name: DeleteExpiredIntegrationTokens :execrows
DELETE FROM integrations_tokens WHERE expires_at <= NOW();

-- name: InsertIntegrationCalls :exec
--
-- Records a batch of calls, the arrays read side by side; an empty scope,
-- target type or id is NULL. The calls of an integration deleted meanwhile
-- are dropped.
--
INSERT INTO integration_calls (integration, workspace, method, route, scope, status, outcome, target_type, target_id,
                               duration_ms, created_at)
SELECT c.integration, c.workspace, c.method, c.route, NULLIF(c.scope, ''), c.status, c.outcome,
       NULLIF(c.target_type, ''), NULLIF(c.target_id, ''), c.duration_ms, c.created_at
FROM (
    SELECT unnest(sqlc.arg(integrations)::UUID[])          AS integration,
           unnest(sqlc.arg(workspaces)::UUID[])            AS workspace,
           unnest(sqlc.arg(methods)::TEXT[])               AS method,
           unnest(sqlc.arg(routes)::TEXT[])                AS route,
           unnest(sqlc.arg(scopes)::TEXT[])                AS scope,
           unnest(sqlc.arg(statuses)::INTEGER[])           AS status,
           unnest(sqlc.arg(outcomes)::TEXT[])              AS outcome,
           unnest(sqlc.arg(target_types)::TEXT[])          AS target_type,
           unnest(sqlc.arg(target_ids)::TEXT[])            AS target_id,
           unnest(sqlc.arg(durations_ms)::INTEGER[])       AS duration_ms,
           unnest(sqlc.arg(created_ats)::TIMESTAMPTZ[])    AS created_at
) c
WHERE EXISTS (SELECT 1 FROM integrations i WHERE i.id = c.integration);

-- name: SelectIntegrationCalls :many
--
-- An integration's calls, newest first, with the total.
--
SELECT *, COUNT(1) OVER () AS full_count
FROM integration_calls
WHERE integration = sqlc.arg(integration)::UUID
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit)::INTEGER OFFSET sqlc.arg(row_offset)::INTEGER;

-- name: DeleteIntegrationCallsBefore :execrows
DELETE FROM integration_calls WHERE created_at < sqlc.arg(before)::TIMESTAMPTZ;
