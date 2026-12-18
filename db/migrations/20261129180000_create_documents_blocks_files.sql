-- +goose Up
-- +goose StatementBegin
-- The files a block references, at any depth of its content (an image in
-- a column, an attachment in a callout...). `documents_blocks.file` stays
-- the file a top-level image or attachment block embeds. A file's
-- deletion drops its links; the blocks keep their content and point at a
-- file that no longer exists.
CREATE TABLE IF NOT EXISTS documents_blocks_files
(
    block UUID NOT NULL,
    file  UUID NOT NULL
);

ALTER TABLE documents_blocks_files ADD CONSTRAINT documents_blocks_files_pk PRIMARY KEY (block, file);

ALTER TABLE documents_blocks_files
    ADD CONSTRAINT documents_blocks_files_block_fk
        FOREIGN KEY (block) REFERENCES documents_blocks(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_blocks_files
    ADD CONSTRAINT documents_blocks_files_file_fk
        FOREIGN KEY (file) REFERENCES files(id) ON UPDATE CASCADE ON DELETE CASCADE;

-- Where a file is used.
CREATE INDEX IF NOT EXISTS documents_blocks_files_file_index ON documents_blocks_files(file);

INSERT INTO documents_blocks_files (block, file)
SELECT id, file FROM documents_blocks WHERE file IS NOT NULL
ON CONFLICT DO NOTHING;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_blocks_files;
-- +goose StatementEnd
