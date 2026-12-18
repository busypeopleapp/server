-- +goose Up
-- +goose StatementBegin

-- The REST API calls of the integrations, shown to the workspace admins:
-- never their bodies nor answers. `route` is the route's template
-- (`/projects/{id}/tasks`), not the path called; `scope` the integration
-- scope the route declares (`*` for any integration, NULL for a route
-- closed to them); `target_*` the object the path names, if any. Written
-- in batches, after the answer; deleted with their integration, and by
-- the retention cleaner (integrations.calls_retention_days).
CREATE TABLE IF NOT EXISTS integration_calls
(
    id          UUID        NOT NULL DEFAULT uuidv7(),
    integration UUID        NOT NULL,
    workspace   UUID        NOT NULL,
    method      TEXT        NOT NULL,
    route       TEXT        NOT NULL,
    scope       TEXT        NULL,
    status      INTEGER     NOT NULL,
    outcome     TEXT        NOT NULL,
    target_type TEXT        NULL,
    target_id   TEXT        NULL,
    duration_ms INTEGER     NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE integration_calls ADD CONSTRAINT integration_calls_pk PRIMARY KEY (id);
ALTER TABLE integration_calls
    ADD CONSTRAINT integration_calls_outcome_check
        CHECK (outcome IN ('ok', 'denied', 'rate_limited', 'client_error', 'server_error'));
ALTER TABLE integration_calls
    ADD CONSTRAINT integration_calls_integration_fk
        FOREIGN KEY (integration) REFERENCES integrations(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE integration_calls
    ADD CONSTRAINT integration_calls_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- An integration's calls, newest first.
CREATE INDEX IF NOT EXISTS integration_calls_integration_created_at_index
    ON integration_calls(integration, created_at DESC);
-- The retention cleaner.
CREATE INDEX IF NOT EXISTS integration_calls_created_at_index ON integration_calls(created_at);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS integration_calls;

-- +goose StatementEnd
