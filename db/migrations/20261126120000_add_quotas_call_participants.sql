-- +goose Up
-- +goose StatementBegin

-- Most people in a call of the workspaces with the quota (NULL: unlimited).
ALTER TABLE quotas ADD COLUMN IF NOT EXISTS call_participants INTEGER NULL CHECK (call_participants >= 2);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE quotas DROP COLUMN IF EXISTS call_participants;
-- +goose StatementEnd
