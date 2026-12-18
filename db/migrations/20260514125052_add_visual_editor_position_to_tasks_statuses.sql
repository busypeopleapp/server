-- +goose Up
-- +goose StatementBegin

-- Optional 2D position used by the visual flow editor to lay each
-- status node out on its canvas. Nullable: a status without a
-- recorded position falls back to the editor's default placement.
ALTER TABLE tasks_statuses ADD COLUMN visual_editor_x DOUBLE PRECISION;
ALTER TABLE tasks_statuses ADD COLUMN visual_editor_y DOUBLE PRECISION;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE tasks_statuses DROP COLUMN visual_editor_x;
ALTER TABLE tasks_statuses DROP COLUMN visual_editor_y;

-- +goose StatementEnd
