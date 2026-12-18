-- +goose Up
-- +goose StatementBegin

-- People from outside the workspace decide on page versions as members do:
-- they approve one, or ask for changes (internal/pkg/documents/README.md).
-- What they did before is an approval.
ALTER TABLE documents_guests_approvals
    ADD COLUMN IF NOT EXISTS decision document_approval_decision NOT NULL DEFAULT 'approved';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

-- Without the column, asking for changes would read as an approval.
DELETE FROM documents_guests_approvals WHERE decision <> 'approved';
ALTER TABLE documents_guests_approvals DROP COLUMN IF EXISTS decision;
-- +goose StatementEnd
