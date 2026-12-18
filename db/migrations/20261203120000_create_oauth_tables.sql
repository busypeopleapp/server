-- +goose Up
-- +goose StatementBegin

-- OAuth 2.1 clients of the authorization server (apps such as Claude,
-- ChatGPT or Cursor reaching the MCP server), for every workspace. See
-- internal/pkg/oauth/README.md.
--
-- `client_id` is what the client sends: an id given at dynamic
-- registration (RFC 7591), or, with `metadata_document`, the https URL of
-- its Client ID Metadata Document, fetched again once `fetched_at` is a day
-- old. `secret_hash` (SHA-256) is set for a confidential client
-- (`auth_method` client_secret_post or client_secret_basic), NULL for a
-- public one (`none`, PKCE only).
CREATE TABLE IF NOT EXISTS oauth_clients
(
    id                UUID        NOT NULL DEFAULT uuidv7(),
    client_id         TEXT        NOT NULL,
    metadata_document BOOLEAN     NOT NULL DEFAULT FALSE,
    auth_method       TEXT        NOT NULL DEFAULT 'none',
    secret_hash       BYTEA       NULL,
    name              TEXT        NOT NULL,
    uri               TEXT        NULL,
    logo_uri          TEXT        NULL,
    redirect_uris     TEXT[]      NOT NULL,
    fetched_at        TIMESTAMPTZ NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE oauth_clients ADD CONSTRAINT oauth_clients_pk PRIMARY KEY (id);
ALTER TABLE oauth_clients ADD CONSTRAINT oauth_clients_client_id_unique UNIQUE (client_id);
ALTER TABLE oauth_clients
    ADD CONSTRAINT oauth_clients_auth_method_check
        CHECK (auth_method IN ('none', 'client_secret_post', 'client_secret_basic'));

-- A grant: one user lets one client act on one resource (`mcp`, the name
-- the resource registered with) of one workspace, with scopes of that
-- resource (`mcp:read`, `mcp:write`). Approving the client again replaces
-- the scopes. Revoking it deletes it, with its tokens.
CREATE TABLE IF NOT EXISTS oauth_grants
(
    id           UUID        NOT NULL DEFAULT uuidv7(),
    client       UUID        NOT NULL,
    "user"       UUID        NOT NULL,
    workspace    UUID        NOT NULL,
    resource     TEXT        NOT NULL,
    scopes       TEXT[]      NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ NULL
);

ALTER TABLE oauth_grants ADD CONSTRAINT oauth_grants_pk PRIMARY KEY (id);
ALTER TABLE oauth_grants
    ADD CONSTRAINT oauth_grants_user_workspace_client_resource_unique UNIQUE ("user", workspace, client, resource);
ALTER TABLE oauth_grants
    ADD CONSTRAINT oauth_grants_client_fk
        FOREIGN KEY (client) REFERENCES oauth_clients(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE oauth_grants
    ADD CONSTRAINT oauth_grants_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE oauth_grants
    ADD CONSTRAINT oauth_grants_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- "the grants of a user in a workspace".
CREATE INDEX IF NOT EXISTS oauth_grants_workspace_user_index ON oauth_grants(workspace, "user");
-- The cleaner's "clients without any grant".
CREATE INDEX IF NOT EXISTS oauth_grants_client_index ON oauth_grants(client);

-- The tokens of a grant, kept as their SHA-256: opaque access tokens and
-- refresh tokens. A refresh token is used once (`used_at`): using it again
-- revokes its grant. Expired ones are deleted by the cleaner.
CREATE TABLE IF NOT EXISTS oauth_tokens
(
    id         UUID        NOT NULL DEFAULT uuidv7(),
    "grant"    UUID        NOT NULL,
    kind       TEXT        NOT NULL,
    token_hash BYTEA       NOT NULL,
    scopes     TEXT[]      NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE oauth_tokens ADD CONSTRAINT oauth_tokens_pk PRIMARY KEY (id);
ALTER TABLE oauth_tokens ADD CONSTRAINT oauth_tokens_token_hash_unique UNIQUE (token_hash);
ALTER TABLE oauth_tokens ADD CONSTRAINT oauth_tokens_kind_check CHECK (kind IN ('access', 'refresh'));
ALTER TABLE oauth_tokens
    ADD CONSTRAINT oauth_tokens_grant_fk
        FOREIGN KEY ("grant") REFERENCES oauth_grants(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS oauth_tokens_grant_index ON oauth_tokens("grant");
CREATE INDEX IF NOT EXISTS oauth_tokens_expires_at_index ON oauth_tokens(expires_at);

-- The calls a client made to a resource with a grant (MCP tool calls), for
-- the user to see what an app did: never their arguments nor results.
-- `tool` is what was called; `target_*` is what a call acted on, if
-- anything. A revoked grant (or a client gone) leaves its calls until the
-- retention cleaner deletes them.
CREATE TABLE IF NOT EXISTS oauth_calls
(
    id            UUID        NOT NULL DEFAULT uuidv7(),
    "grant"       UUID        NULL,
    "user"        UUID        NOT NULL,
    workspace     UUID        NOT NULL,
    client        UUID        NULL,
    resource      TEXT        NOT NULL,
    tool          TEXT        NOT NULL,
    outcome       TEXT        NOT NULL,
    error_message TEXT        NULL,
    target_type   TEXT        NULL,
    target_id     TEXT        NULL,
    target_label  TEXT        NULL,
    duration_ms   INTEGER     NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE oauth_calls ADD CONSTRAINT oauth_calls_pk PRIMARY KEY (id);
ALTER TABLE oauth_calls
    ADD CONSTRAINT oauth_calls_outcome_check CHECK (outcome IN ('ok', 'error', 'denied', 'rate_limited'));
ALTER TABLE oauth_calls
    ADD CONSTRAINT oauth_calls_grant_fk
        FOREIGN KEY ("grant") REFERENCES oauth_grants(id)
            ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE oauth_calls
    ADD CONSTRAINT oauth_calls_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE oauth_calls
    ADD CONSTRAINT oauth_calls_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE oauth_calls
    ADD CONSTRAINT oauth_calls_client_fk
        FOREIGN KEY (client) REFERENCES oauth_clients(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- A grant's calls, newest first, and its count over 30 days.
CREATE INDEX IF NOT EXISTS oauth_calls_grant_created_at_index ON oauth_calls("grant", created_at DESC);
-- The retention cleaner.
CREATE INDEX IF NOT EXISTS oauth_calls_created_at_index ON oauth_calls(created_at);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS oauth_calls;
DROP TABLE IF EXISTS oauth_tokens;
DROP TABLE IF EXISTS oauth_grants;
DROP TABLE IF EXISTS oauth_clients;
-- +goose StatementEnd
