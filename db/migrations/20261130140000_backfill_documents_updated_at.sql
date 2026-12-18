-- +goose Up
-- +goose StatementBegin
-- A document's updated_at now moves with each version saved
-- (internal/pkg/documents): catch up with the versions saved before.
UPDATE documents d SET updated_at = v.latest
FROM (SELECT document, MAX(created_at) AS latest FROM documents_versions GROUP BY document) v
WHERE v.document = d.id AND v.latest > d.updated_at;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT 1;
-- +goose StatementEnd
