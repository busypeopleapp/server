-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS users_names
(
    "user"                 UUID                NOT NULL,
    workspace              UUID                NULL,
    title                  VARCHAR(8)          NULL,
    first_name             VARCHAR(128)        NULL,
    middle_name            VARCHAR(128)        NULL,
    last_name              VARCHAR(128)        NULL,
    nickname               VARCHAR(64)         NULL
);

ALTER TABLE users_names
    ADD CONSTRAINT users_names_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE users_names
    ADD CONSTRAINT users_names_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE users_names
    ADD CONSTRAINT users_names_unique
        UNIQUE NULLS NOT DISTINCT ("user", workspace);

CREATE INDEX users_names_last_name_trgm ON users_names USING GIN (last_name gin_trgm_ops);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS users_names;
-- +goose StatementEnd
