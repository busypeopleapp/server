-- +goose Up
-- +goose StatementBegin
-- Azure Blob Storage containers (internal/pkg/storage/storer/azblob.go).
-- ADD VALUE runs in goose's transaction (PostgreSQL 12 and later allow
-- it): the value is only unusable inside that transaction, and nothing
-- here uses it.
ALTER TYPE storage_type ADD VALUE IF NOT EXISTS 'azblob';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Enum values cannot be dropped: 'azblob' stays. Its storages are kept,
-- and code older than this migration does not open them.
SELECT 1;
-- +goose StatementEnd
