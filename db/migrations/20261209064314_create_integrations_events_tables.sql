-- +goose Up
-- +goose StatementBegin

-- The events an integration receives, one row per integration and event:
-- `id` (UUIDv7, so increasing) is the event id the integration sees, and
-- the one it catches up from over the WebSocket. `source` is the broker
-- message the event came from, so a message handled twice adds nothing.
-- Rows are kept for a retention period, then deleted by the worker. See
-- internal/pkg/integrations/README.md.
CREATE TABLE IF NOT EXISTS integrations_events
(
    id          UUID        NOT NULL DEFAULT uuidv7(),
    integration UUID        NOT NULL,
    workspace   UUID        NOT NULL,
    event_type  TEXT        NOT NULL,
    payload     JSONB       NOT NULL,
    source      UUID        NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE integrations_events ADD CONSTRAINT integrations_events_pk PRIMARY KEY (id);
ALTER TABLE integrations_events
    ADD CONSTRAINT integrations_events_integration_fk
        FOREIGN KEY (integration) REFERENCES integrations(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE integrations_events
    ADD CONSTRAINT integrations_events_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE UNIQUE INDEX IF NOT EXISTS integrations_events_source_unique
    ON integrations_events(integration, source, event_type) WHERE source IS NOT NULL;
-- An integration's events in order, for the catch-up.
CREATE INDEX IF NOT EXISTS integrations_events_integration_index ON integrations_events(integration, id);
-- The retention sweep.
CREATE INDEX IF NOT EXISTS integrations_events_created_at_index ON integrations_events(created_at);

-- The webhook delivery of an event: `pending` until the integration
-- answers 2xx (`delivered`) or it is given up (`dropped`, with why:
-- `backlog` past the integration's backlog, `expired` after a day of
-- failures, `removed` with the integration, `no_webhook` when its
-- manifest no longer names one). A worker claims the pending ones due by
-- moving their `next_attempt_at` forward (a lease), so several server
-- instances share them and a crash only delays a delivery.
CREATE TABLE IF NOT EXISTS integrations_deliveries
(
    event           UUID        NOT NULL,
    integration     UUID        NOT NULL,
    state           TEXT        NOT NULL DEFAULT 'pending',
    attempts        INTEGER     NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_attempt_at TIMESTAMPTZ NULL,
    last_status     INTEGER     NULL,
    last_error      TEXT        NULL,
    dropped_reason  TEXT        NULL,
    delivered_at    TIMESTAMPTZ NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE integrations_deliveries ADD CONSTRAINT integrations_deliveries_pk PRIMARY KEY (event);
ALTER TABLE integrations_deliveries
    ADD CONSTRAINT integrations_deliveries_state_check
        CHECK (state IN ('pending', 'delivered', 'dropped'));
ALTER TABLE integrations_deliveries
    ADD CONSTRAINT integrations_deliveries_dropped_reason_check
        CHECK (dropped_reason IS NULL OR dropped_reason IN ('backlog', 'expired', 'removed', 'no_webhook'));
ALTER TABLE integrations_deliveries
    ADD CONSTRAINT integrations_deliveries_event_fk
        FOREIGN KEY (event) REFERENCES integrations_events(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE integrations_deliveries
    ADD CONSTRAINT integrations_deliveries_integration_fk
        FOREIGN KEY (integration) REFERENCES integrations(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- The deliveries due.
CREATE INDEX IF NOT EXISTS integrations_deliveries_due_index
    ON integrations_deliveries(next_attempt_at) WHERE state = 'pending';
-- An integration's delivery log, newest first, and its backlog.
CREATE INDEX IF NOT EXISTS integrations_deliveries_integration_index
    ON integrations_deliveries(integration, event);

-- The webhook health of an integration: failing since the first failure
-- after a success, paused after a day of failures (nothing is sent but a
-- probe, every `probe_at`), until an admin resumes it or a probe gets an
-- answer. No row: healthy.
CREATE TABLE IF NOT EXISTS integrations_webhooks
(
    integration   UUID        NOT NULL,
    failing_since TIMESTAMPTZ NULL,
    paused_at     TIMESTAMPTZ NULL,
    probe_at      TIMESTAMPTZ NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE integrations_webhooks ADD CONSTRAINT integrations_webhooks_pk PRIMARY KEY (integration);
ALTER TABLE integrations_webhooks
    ADD CONSTRAINT integrations_webhooks_integration_fk
        FOREIGN KEY (integration) REFERENCES integrations(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS integrations_webhooks_probe_at_index
    ON integrations_webhooks(probe_at) WHERE paused_at IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS integrations_webhooks;
DROP TABLE IF EXISTS integrations_deliveries;
DROP TABLE IF EXISTS integrations_events;

-- +goose StatementEnd
