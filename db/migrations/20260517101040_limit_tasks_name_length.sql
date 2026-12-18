-- +goose Up
-- +goose StatementBegin

-- Mirror the application-level MaxTaskNameLength (256) at the column
-- type. The domain layer already rejects longer names with
-- ErrInvalidTaskName; this turns the limit into a hard DDL guarantee.
ALTER TABLE tasks ALTER COLUMN name TYPE VARCHAR(256);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE tasks ALTER COLUMN name TYPE TEXT;

-- +goose StatementEnd
