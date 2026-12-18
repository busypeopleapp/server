-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS documents_versions_blocks
(
    document_version  UUID          NOT NULL,
    block_id          UUID          NOT NULL,
    block_order       INTEGER       NOT NULL
);

ALTER TABLE documents_versions_blocks
    ADD CONSTRAINT documents_versions_blocks_document_version_fk
        FOREIGN KEY (document_version) REFERENCES documents_versions(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE documents_versions_blocks
    ADD CONSTRAINT documents_versions_blocks_block_id_fk
        FOREIGN KEY (block_id) REFERENCES documents_blocks(id)
            ON UPDATE CASCADE ON DELETE RESTRICT;

ALTER TABLE documents_versions_blocks
    ADD CONSTRAINT documents_versions_blocks_pk
        PRIMARY KEY (document_version, block_id);

-- One block per position within a version.
CREATE UNIQUE INDEX documents_versions_blocks_order_unique
    ON documents_versions_blocks(document_version, block_order);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_versions_blocks;
-- +goose StatementEnd
