-- +goose Up
-- +goose StatementBegin
--
-- Trigram index on users_names.first_name to speed up the case-
-- insensitive ILIKE '%text%' search used by the workspace member
-- search route. The schema already has an equivalent index on
-- last_name (`users_names_last_name_trgm`) — this mirrors it so
-- queries that look across first_name AND last_name can use a GIN
-- index on either branch.
--
CREATE INDEX IF NOT EXISTS users_names_first_name_trgm
    ON users_names USING GIN (first_name gin_trgm_ops);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS users_names_first_name_trgm;
-- +goose StatementEnd
