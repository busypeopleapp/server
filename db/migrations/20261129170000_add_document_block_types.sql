-- +goose Up
-- The top-level blocks of the documents schema (internal/pkg/documents
-- schema.go), stored one row each like the others.
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'table';
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'callout';
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'details';
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'columns';
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'taskList';
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'tableOfContents';
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'mathBlock';
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'diagram';
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'messageQuote';
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'eventCard';
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'pageLink';
ALTER TYPE document_block_type ADD VALUE IF NOT EXISTS 'widget';

-- +goose Down
-- Enum values cannot be dropped; blocks of these types would be left
-- without a type.
SELECT 1;
