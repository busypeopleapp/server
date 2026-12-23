-- +goose Up
-- +goose StatementBegin

-- A workspace without a storage takes no file. `no_storage` tells the one
-- created so on purpose from the one waiting for the instance's first
-- storage, which gets it once created. Until now files of a workspace
-- without a storage went to the default one, and nobody could ask for
-- none: give these workspaces the default storage, where their files are.
ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS no_storage BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE workspaces ADD CONSTRAINT workspaces_no_storage_check CHECK (NOT no_storage OR storage IS NULL);

UPDATE workspaces SET storage = s.id
FROM storages s
WHERE s.is_default AND workspaces.storage IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE workspaces DROP CONSTRAINT IF EXISTS workspaces_no_storage_check;
ALTER TABLE workspaces DROP COLUMN IF EXISTS no_storage;

-- +goose StatementEnd
