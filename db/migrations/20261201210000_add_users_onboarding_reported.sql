-- +goose Up
-- +goose StatementBegin
-- The steps of the "Get set up" checklist the client reports done, which
-- the server cannot read (internal/pkg/onboarding): {step: done_at}.
ALTER TABLE users_onboarding ADD COLUMN IF NOT EXISTS reported JSONB NOT NULL DEFAULT '{}'::JSONB;

ALTER TABLE users_onboarding
    ADD CONSTRAINT users_onboarding_reported_check CHECK (jsonb_typeof(reported) = 'object');
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE users_onboarding DROP CONSTRAINT IF EXISTS users_onboarding_reported_check;
ALTER TABLE users_onboarding DROP COLUMN IF EXISTS reported;
-- +goose StatementEnd
