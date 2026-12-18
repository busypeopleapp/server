-- +goose Up
-- +goose StatementBegin
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'image';
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'attachment';

-- The file an `image` / `attachment` block points at. The same id also
-- rides in the block's ProseMirror attrs; this column is what gives the
-- link referential integrity.
--
-- SET NULL, not RESTRICT: every version is kept forever, so RESTRICT would
-- make a file undeletable the moment it was embedded once. A block whose
-- file is gone keeps its content and renders as a broken reference.
ALTER TABLE documents_blocks ADD COLUMN file UUID NULL;

ALTER TABLE documents_blocks
    ADD CONSTRAINT documents_blocks_file_fk
        FOREIGN KEY (file) REFERENCES files(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- Backs the ON DELETE SET NULL lookup and any "where is this file used"
-- query.
CREATE INDEX IF NOT EXISTS documents_blocks_file_index
    ON documents_blocks (file) WHERE file IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM documents_versions_blocks
WHERE block_id IN (
    SELECT id FROM documents_blocks WHERE block_type IN ('image', 'attachment')
);
DELETE FROM documents_blocks WHERE block_type IN ('image', 'attachment');

DROP INDEX IF EXISTS documents_blocks_file_index;
ALTER TABLE documents_blocks DROP CONSTRAINT IF EXISTS documents_blocks_file_fk;
ALTER TABLE documents_blocks DROP COLUMN IF EXISTS file;

ALTER TYPE document_block_type RENAME TO document_block_type_old;

CREATE TYPE document_block_type AS ENUM (
    'paragraph',
    'heading',
    'blockquote',
    'bulletList',
    'orderedList',
    'listItem',
    'codeBlock',
    'hardBreak',
    'horizontalRule'
);

ALTER TABLE documents_blocks
    ALTER COLUMN block_type TYPE document_block_type
    USING block_type::TEXT::document_block_type;

DROP TYPE document_block_type_old;
-- +goose StatementEnd
