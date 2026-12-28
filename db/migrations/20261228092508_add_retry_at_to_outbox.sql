-- +goose Up
-- +goose StatementBegin

-- When a message the broker refused may be sent again: the processor also
-- runs on every new message, which would use up its attempts at once.
ALTER TABLE outbox ADD COLUMN IF NOT EXISTS retry_at TIMESTAMPTZ NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE outbox DROP COLUMN IF EXISTS retry_at;

-- +goose StatementEnd
