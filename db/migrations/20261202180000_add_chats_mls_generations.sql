-- +goose Up
-- +goose StatementBegin

-- Private chats (see internal/pkg/chats/README.md): a chat's MLS group
-- restarts when no active member is left to add devices to it. Each
-- restart is a new generation, whose epochs count from 0 again.
ALTER TABLE chats ADD COLUMN IF NOT EXISTS mls_generation BIGINT NOT NULL DEFAULT 0;

-- The generation of the group whose keys open an encrypted message, and
-- each of its previous versions; NULL where the epoch is.
ALTER TABLE chats_messages ADD COLUMN IF NOT EXISTS mls_generation BIGINT NULL;
UPDATE chats_messages SET mls_generation = 0 WHERE epoch IS NOT NULL AND mls_generation IS NULL;
ALTER TABLE chats_messages
    ADD CONSTRAINT chats_messages_mls_generation_check CHECK ((epoch IS NULL) = (mls_generation IS NULL));

ALTER TABLE chats_messages_edits ADD COLUMN IF NOT EXISTS mls_generation BIGINT NULL;
UPDATE chats_messages_edits SET mls_generation = 0 WHERE epoch IS NOT NULL AND mls_generation IS NULL;
ALTER TABLE chats_messages_edits
    ADD CONSTRAINT chats_messages_edits_mls_generation_check CHECK ((epoch IS NULL) = (mls_generation IS NULL));

-- Commits and welcomes belong to a generation; a restart deletes them.
ALTER TABLE chats_mls_commits ADD COLUMN IF NOT EXISTS generation BIGINT NOT NULL DEFAULT 0;
ALTER TABLE chats_mls_commits DROP CONSTRAINT IF EXISTS chats_mls_commits_pk;
ALTER TABLE chats_mls_commits ADD CONSTRAINT chats_mls_commits_pk PRIMARY KEY (workspace, chat, generation, epoch);

ALTER TABLE chats_mls_welcomes ADD COLUMN IF NOT EXISTS generation BIGINT NOT NULL DEFAULT 0;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE chats_mls_welcomes DROP COLUMN IF EXISTS generation;
DELETE FROM chats_mls_commits WHERE generation <> 0;
ALTER TABLE chats_mls_commits DROP CONSTRAINT IF EXISTS chats_mls_commits_pk;
ALTER TABLE chats_mls_commits ADD CONSTRAINT chats_mls_commits_pk PRIMARY KEY (workspace, chat, epoch);
ALTER TABLE chats_mls_commits DROP COLUMN IF EXISTS generation;
ALTER TABLE chats_messages_edits DROP CONSTRAINT IF EXISTS chats_messages_edits_mls_generation_check;
ALTER TABLE chats_messages_edits DROP COLUMN IF EXISTS mls_generation;
ALTER TABLE chats_messages DROP CONSTRAINT IF EXISTS chats_messages_mls_generation_check;
ALTER TABLE chats_messages DROP COLUMN IF EXISTS mls_generation;
ALTER TABLE chats DROP COLUMN IF EXISTS mls_generation;
-- +goose StatementEnd
