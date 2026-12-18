--
-- OAuth authorization server (`oauth_clients` and their logos in
-- `oauth_client_logos`, `oauth_grants`, `oauth_tokens`) and the history of the calls made with grants
-- (`oauth_calls`). See
-- internal/pkg/oauth/README.md
--

-- name: InsertOAuthClient :one
INSERT INTO oauth_clients (client_id, metadata_document, auth_method, secret_hash, name, uri, logo_uri,
                           redirect_uris, fetched_at)
VALUES (sqlc.arg(client_id)::TEXT, sqlc.arg(metadata_document)::BOOLEAN, sqlc.arg(auth_method)::TEXT,
        sqlc.narg(secret_hash)::BYTEA, sqlc.arg(name)::TEXT, sqlc.narg(uri)::TEXT, sqlc.narg(logo_uri)::TEXT,
        sqlc.arg(redirect_uris)::TEXT[], sqlc.narg(fetched_at)::TIMESTAMPTZ)
RETURNING *;

-- name: UpsertOAuthMetadataClient :one
--
-- Keeps a client known by its metadata document, as fetched now.
--
INSERT INTO oauth_clients (client_id, metadata_document, auth_method, name, uri, logo_uri, redirect_uris,
                           fetched_at)
VALUES (sqlc.arg(client_id)::TEXT, TRUE, 'none', sqlc.arg(name)::TEXT, sqlc.narg(uri)::TEXT,
        sqlc.narg(logo_uri)::TEXT, sqlc.arg(redirect_uris)::TEXT[], NOW())
ON CONFLICT (client_id) DO UPDATE
    SET name = EXCLUDED.name, uri = EXCLUDED.uri, logo_uri = EXCLUDED.logo_uri,
        redirect_uris = EXCLUDED.redirect_uris, fetched_at = EXCLUDED.fetched_at
    WHERE oauth_clients.metadata_document
RETURNING *;

-- name: SelectOAuthClientByClientID :one
SELECT * FROM oauth_clients WHERE client_id = sqlc.arg(client_id)::TEXT;

-- name: SelectOAuthClient :one
SELECT * FROM oauth_clients WHERE id = sqlc.arg(id)::UUID;

-- name: DeleteUnusedOAuthClients :execrows
--
-- Clients without any grant, registered or fetched before a time.
--
DELETE FROM oauth_clients c
WHERE c.created_at < sqlc.arg(before)::TIMESTAMPTZ
  AND NOT EXISTS (SELECT 1 FROM oauth_grants g WHERE g.client = c.id);

-- name: SelectOAuthClientLogoState :one
--
-- Where a client's logo comes from, its hash and when it was last fetched,
-- without the image.
--
SELECT source, image_hash, fetched_at FROM oauth_client_logos WHERE client = sqlc.arg(client)::UUID;

-- name: SelectOAuthClientLogoHashes :many
--
-- The hashes of the logos of clients, for those with one.
--
SELECT client, image_hash::TEXT AS image_hash
FROM oauth_client_logos
WHERE client = ANY(sqlc.arg(clients)::UUID[]) AND image_hash IS NOT NULL;

-- name: SelectOAuthClientLogo :one
--
-- A client's logo, when a fetch worked.
--
SELECT image::BYTEA AS image, content_type::TEXT AS content_type, image_hash::TEXT AS image_hash
FROM oauth_client_logos
WHERE client = sqlc.arg(client)::UUID AND image IS NOT NULL;

-- name: UpsertOAuthClientLogo :exec
--
-- Keeps a client's logo, as fetched now.
--
INSERT INTO oauth_client_logos (client, source, image, content_type, image_hash, fetched_at)
VALUES (sqlc.arg(client)::UUID, sqlc.arg(source)::TEXT, sqlc.arg(image)::BYTEA, sqlc.arg(content_type)::TEXT,
        sqlc.arg(image_hash)::TEXT, NOW())
ON CONFLICT (client) DO UPDATE
    SET source = EXCLUDED.source, image = EXCLUDED.image, content_type = EXCLUDED.content_type,
        image_hash = EXCLUDED.image_hash, fetched_at = EXCLUDED.fetched_at;

-- name: MarkOAuthClientLogoFailed :exec
--
-- Records a failed fetch of a client's logo, keeping the image it had.
--
INSERT INTO oauth_client_logos (client, source, fetched_at)
VALUES (sqlc.arg(client)::UUID, sqlc.arg(source)::TEXT, NOW())
ON CONFLICT (client) DO UPDATE SET source = EXCLUDED.source, fetched_at = EXCLUDED.fetched_at;

-- name: DeleteOAuthClientLogo :exec
DELETE FROM oauth_client_logos WHERE client = sqlc.arg(client)::UUID;

-- name: UpsertOAuthGrant :one
--
-- Grants a client access to a resource of a workspace for a user, or
-- replaces the scopes of the grant it has.
--
INSERT INTO oauth_grants (client, "user", workspace, resource, scopes)
VALUES (sqlc.arg(client)::UUID, sqlc.arg(user_id)::UUID, sqlc.arg(workspace)::UUID, sqlc.arg(resource)::TEXT,
        sqlc.arg(scopes)::TEXT[])
ON CONFLICT ("user", workspace, client, resource) DO UPDATE SET scopes = EXCLUDED.scopes, updated_at = NOW()
RETURNING *;

-- name: SelectOAuthGrant :one
SELECT * FROM oauth_grants WHERE id = sqlc.arg(id)::UUID;

-- name: SelectOAuthGrants :many
--
-- The grants of a user in a workspace, newest first, with their client and
-- their calls of the last 30 days.
--
SELECT sqlc.embed(g), sqlc.embed(c),
       (SELECT COUNT(1) FROM oauth_calls m
        WHERE m."grant" = g.id AND m.created_at > NOW() - INTERVAL '30 days')::BIGINT AS calls_30d,
       l.source AS logo_source, l.image_hash AS logo_hash, l.fetched_at AS logo_fetched_at
FROM oauth_grants g
JOIN oauth_clients c ON c.id = g.client
LEFT JOIN oauth_client_logos l ON l.client = c.id
WHERE g.workspace = sqlc.arg(workspace)::UUID AND g."user" = sqlc.arg(user_id)::UUID
ORDER BY g.created_at DESC, g.id DESC;

-- name: DeleteOAuthGrant :execrows
DELETE FROM oauth_grants WHERE id = sqlc.arg(id)::UUID;

-- name: DeleteUserOAuthGrant :execrows
DELETE FROM oauth_grants
WHERE id = sqlc.arg(id)::UUID AND workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID;

-- name: TouchOAuthGrant :exec
--
-- Records a use of a grant, at most once a minute.
--
UPDATE oauth_grants SET last_used_at = NOW()
WHERE id = sqlc.arg(id)::UUID AND (last_used_at IS NULL OR last_used_at < NOW() - INTERVAL '1 minute');

-- name: InsertOAuthToken :exec
INSERT INTO oauth_tokens ("grant", kind, token_hash, scopes, expires_at)
VALUES (sqlc.arg(grant_id)::UUID, sqlc.arg(kind)::TEXT, sqlc.arg(token_hash)::BYTEA, sqlc.arg(scopes)::TEXT[],
        sqlc.arg(expires_at)::TIMESTAMPTZ);

-- name: SelectOAuthToken :one
--
-- A token with its grant.
--
SELECT sqlc.embed(t), sqlc.embed(g)
FROM oauth_tokens t
JOIN oauth_grants g ON g.id = t."grant"
WHERE t.token_hash = sqlc.arg(token_hash)::BYTEA;

-- name: UseOAuthRefreshToken :execrows
--
-- Marks a refresh token used, once.
--
UPDATE oauth_tokens SET used_at = NOW()
WHERE id = sqlc.arg(id)::UUID AND kind = 'refresh' AND used_at IS NULL;

-- name: DeleteExpiredOAuthTokens :execrows
DELETE FROM oauth_tokens WHERE expires_at < sqlc.arg(before)::TIMESTAMPTZ;

-- name: InsertOAuthCall :exec
INSERT INTO oauth_calls ("grant", "user", workspace, client, resource, tool, outcome, error_message, target_type,
                         target_id, target_label, duration_ms)
VALUES (sqlc.narg(grant_id)::UUID, sqlc.arg(user_id)::UUID, sqlc.arg(workspace)::UUID, sqlc.narg(client)::UUID,
        sqlc.arg(resource)::TEXT, sqlc.arg(tool)::TEXT, sqlc.arg(outcome)::TEXT, sqlc.narg(error_message)::TEXT, sqlc.narg(target_type)::TEXT,
        sqlc.narg(target_id)::TEXT, sqlc.narg(target_label)::TEXT, sqlc.arg(duration_ms)::INTEGER);

-- name: SelectOAuthCalls :many
--
-- A grant's calls, newest first, with the total.
--
SELECT *, COUNT(1) OVER () AS full_count
FROM oauth_calls
WHERE "grant" = sqlc.arg(grant_id)::UUID
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit)::INTEGER OFFSET sqlc.arg(row_offset)::INTEGER;

-- name: DeleteOAuthCallsBefore :execrows
DELETE FROM oauth_calls WHERE created_at < sqlc.arg(before)::TIMESTAMPTZ;
