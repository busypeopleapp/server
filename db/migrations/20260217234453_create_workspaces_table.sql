-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS workspaces
(
    id                     UUID                NOT NULL DEFAULT uuidv7(),
    name                   VARCHAR(30)         NOT NULL,
    slug                   VARCHAR(64)         NOT NULL,
    description            TEXT                NULL
);

ALTER TABLE workspaces ADD CONSTRAINT workspaces_pk PRIMARY KEY (id);
CREATE UNIQUE INDEX IF NOT EXISTS workspaces_slug_index ON workspaces(slug);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS workspaces;
-- +goose StatementEnd
