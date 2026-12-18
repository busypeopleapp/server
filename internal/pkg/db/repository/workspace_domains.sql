-- name: InsertWorkspaceDomain :one
INSERT INTO workspace_domains (workspace, domain, token)
VALUES (@workspace, @domain, @token)
RETURNING *;

-- name: SelectWorkspaceDomains :many
SELECT * FROM workspace_domains WHERE workspace = $1 ORDER BY domain;

-- name: SelectWorkspaceDomain :one
SELECT * FROM workspace_domains WHERE id = $1 AND workspace = $2;

-- name: CountWorkspaceDomains :one
SELECT COUNT(1)::BIGINT FROM workspace_domains WHERE workspace = $1;

-- name: WorkspaceDomainVerifiedElsewhere :one
SELECT EXISTS (
    SELECT 1 FROM workspace_domains
    WHERE domain = @domain AND workspace <> @workspace AND verified_at IS NOT NULL
)::BOOLEAN;

-- name: WorkspaceDomainCovered :one
--
-- Whether a workspace verified a domain, and its last check did not fail.
--
SELECT EXISTS (
    SELECT 1 FROM workspace_domains
    WHERE workspace = @workspace AND domain = @domain
        AND verified_at IS NOT NULL AND suspended_at IS NULL
)::BOOLEAN;

-- name: VerifyWorkspaceDomain :one
UPDATE workspace_domains SET
    verified_at = COALESCE(verified_at, NOW()),
    last_checked_at = NOW(),
    suspended_at = NULL
WHERE id = @id AND workspace = @workspace
RETURNING *;

-- name: DeleteWorkspaceDomain :execrows
DELETE FROM workspace_domains WHERE id = $1 AND workspace = $2;

-- name: ClaimWorkspaceDomainsToCheck :many
--
-- Takes the verified domains last checked before @before, marking them
-- checked now: two servers never check the same domain.
--
UPDATE workspace_domains SET last_checked_at = NOW()
WHERE id IN (
    SELECT d.id FROM workspace_domains d
    WHERE d.verified_at IS NOT NULL AND (d.last_checked_at IS NULL OR d.last_checked_at < @before)
    ORDER BY d.last_checked_at NULLS FIRST
    LIMIT @max_count
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: ResumeWorkspaceDomain :execrows
UPDATE workspace_domains SET suspended_at = NULL
WHERE id = $1 AND suspended_at IS NOT NULL;

-- name: SuspendWorkspaceDomain :execrows
UPDATE workspace_domains SET suspended_at = NOW()
WHERE id = $1 AND verified_at IS NOT NULL AND suspended_at IS NULL;

-- name: ReleaseWorkspaceDomains :many
--
-- Turns the domains suspended before @before back to pending, freeing them
-- for another workspace.
--
UPDATE workspace_domains SET
    verified_at = NULL,
    last_checked_at = NULL,
    suspended_at = NULL
WHERE suspended_at < @before
RETURNING *;
