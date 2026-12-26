-- +goose Up
-- The system folders of integrations (internal/pkg/documents): `integrations`
-- holds one `integration` folder per integration that writes pages. On
-- their own: a transaction cannot use the enum values it adds.
ALTER TYPE documents_folder_system ADD VALUE IF NOT EXISTS 'integrations';
ALTER TYPE documents_folder_system ADD VALUE IF NOT EXISTS 'integration';

-- +goose Down
-- Enum values cannot be dropped.
SELECT 1;
