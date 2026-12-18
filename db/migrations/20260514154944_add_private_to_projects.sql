-- +goose Up
-- +goose StatementBegin

-- Private projects are hidden from non-members. Public projects (the
-- default) keep the existing read-everywhere / write-only-by-members
-- semantics. Write access for both modes is gated above this column,
-- so the flag only affects visibility.
ALTER TABLE projects ADD COLUMN private BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE projects DROP COLUMN private;

-- +goose StatementEnd
