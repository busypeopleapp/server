-- +goose Up
-- +goose StatementBegin
-- A reminder set alone (internal/pkg/documents): neither of a page nor of a
-- chat, it is its note. A new enum value cannot be used in the transaction
-- that adds it: the next migration lets the table hold such reminders.
ALTER TYPE document_reminder_source ADD VALUE IF NOT EXISTS 'note';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Enum values cannot be dropped: 'note' stays, unused once the next
-- migration is rolled back.
SELECT 1;
-- +goose StatementEnd
