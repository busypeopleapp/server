-- +goose Up
-- +goose StatementBegin
DROP TYPE IF EXISTS locale;
CREATE TYPE locale AS ENUM('en_US', 'fr_FR');
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TYPE IF EXISTS locale;
-- +goose StatementEnd
