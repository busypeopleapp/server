-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS users_workspaces
(
    "user"                 UUID                NOT NULL,
    workspace              UUID                NOT NULL,
    active                 BOOLEAN             NOT NULL DEFAULT FALSE,
    added_on               TIMESTAMPTZ         NOT NULL DEFAULT NOW(),
    is_admin               BOOLEAN             NOT NULL DEFAULT FALSE
);

ALTER TABLE users_workspaces
    ADD CONSTRAINT users_workspaces_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE users_workspaces
    ADD CONSTRAINT users_workspaces_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE UNIQUE INDEX IF NOT EXISTS
  users_workspaces_unique
  ON users_workspaces("user", workspace);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS users_workspaces;
-- +goose StatementEnd
