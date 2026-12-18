-- +goose Up
-- +goose StatementBegin

-- Counting the workspaces of a plan (GET /plans) looks them up by plan.
CREATE INDEX IF NOT EXISTS workspaces_plans_plan_index ON workspaces_plans(plan);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS workspaces_plans_plan_index;

-- +goose StatementEnd
