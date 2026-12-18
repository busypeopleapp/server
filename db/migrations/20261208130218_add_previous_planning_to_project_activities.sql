-- +goose Up
-- +goose StatementBegin

-- What a task left when a move under a parent cleared its planning: on the
-- activity detailed "milestone", the milestone it had (its id, and its name
-- at the time, so the feed can still name it once it is renamed or
-- deleted); on the one detailed "sprint", the sprint number it had. No
-- foreign key: the activity outlives the milestone.

ALTER TABLE projects_activities ADD COLUMN previous_milestone UUID NULL;
ALTER TABLE projects_activities ADD COLUMN previous_milestone_name TEXT NULL;
ALTER TABLE projects_activities ADD COLUMN previous_sprint INT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE projects_activities DROP COLUMN IF EXISTS previous_sprint;
ALTER TABLE projects_activities DROP COLUMN IF EXISTS previous_milestone_name;
ALTER TABLE projects_activities DROP COLUMN IF EXISTS previous_milestone;

-- +goose StatementEnd
