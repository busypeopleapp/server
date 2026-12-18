-- +goose Up
-- +goose StatementBegin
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

CREATE TABLE IF NOT EXISTS documents_blocks
(
    id             UUID                   NOT NULL DEFAULT uuidv7(),
    block_type     document_block_type    NOT NULL,
    content        JSONB                  NOT NULL,
    text_content   TEXT                   NULL,
    created_by     UUID                   NULL,
    created_at     TIMESTAMPTZ            NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ            NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_blocks ADD CONSTRAINT documents_blocks_pk PRIMARY KEY (id);

CREATE INDEX IF NOT EXISTS documents_blocks_text_content_trgm
    ON documents_blocks USING GIN (text_content gin_trgm_ops)
    WHERE text_content IS NOT NULL;

ALTER TABLE documents_blocks
    ADD CONSTRAINT documents_blocks_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_blocks;
DROP TYPE IF EXISTS document_block_type;
-- +goose StatementEnd
