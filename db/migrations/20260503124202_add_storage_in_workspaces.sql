-- +goose Up
-- +goose StatementBegin

ALTER TABLE workspaces ADD COLUMN storage UUID;

ALTER TABLE workspaces
    ADD CONSTRAINT workspaces_storage_fk
        FOREIGN KEY (storage) REFERENCES storages(id)
            ON UPDATE CASCADE ON DELETE RESTRICT;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE workspaces DROP COLUMN storage;

-- +goose StatementEnd
