-- +goose Up
-- +goose StatementBegin
-- A mail goes to a user, or to the address of someone without an account
-- (a person invited from outside the workspace): never both, never none.
ALTER TABLE mails ADD COLUMN IF NOT EXISTS address TEXT NULL;
ALTER TABLE mails ALTER COLUMN recipient DROP NOT NULL;
ALTER TABLE mails
    ADD CONSTRAINT mails_to_check CHECK (num_nonnulls(recipient, address) = 1);

CREATE INDEX IF NOT EXISTS mails_address_expires_index ON mails(expires_at) WHERE address IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS mails_address_expires_index;
ALTER TABLE mails DROP CONSTRAINT IF EXISTS mails_to_check;
DELETE FROM mails WHERE recipient IS NULL;
ALTER TABLE mails ALTER COLUMN recipient SET NOT NULL;
ALTER TABLE mails DROP COLUMN IF EXISTS address;
-- +goose StatementEnd
