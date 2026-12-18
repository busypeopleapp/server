-- +goose Up
-- +goose StatementBegin

-- Routing key of a message published on a routed channel (a workspace
-- id); NULL on the other channels.
ALTER TABLE outbox ADD COLUMN IF NOT EXISTS routing_key TEXT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE outbox DROP COLUMN IF EXISTS routing_key;
-- +goose StatementEnd
