-- +goose Up
-- +goose StatementBegin

-- The member who saved a version of a page: in the editor, as Markdown,
-- by a restore, an import or through an AI app acting as them. NULL for
-- the versions saved before, and once the member is deleted (ON DELETE SET
-- NULL, as documents_blocks.created_by) or erased from the workspace. The
-- partial index serves that erasure.

ALTER TABLE documents_versions ADD COLUMN created_by UUID NULL;
ALTER TABLE documents_versions
    ADD CONSTRAINT documents_versions_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS documents_versions_created_by_index
    ON documents_versions (created_by) WHERE created_by IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS documents_versions_created_by_index;
ALTER TABLE documents_versions DROP CONSTRAINT IF EXISTS documents_versions_created_by_fk;
ALTER TABLE documents_versions DROP COLUMN IF EXISTS created_by;

-- +goose StatementEnd
