-- +goose Up
-- +goose StatementBegin
-- Full-text search of pages (internal/pkg/documents): their names and the
-- Markdown of their blocks, with the language-neutral `simple`
-- configuration.
CREATE INDEX IF NOT EXISTS documents_name_search_index ON documents USING GIN (to_tsvector('simple', name));
CREATE INDEX IF NOT EXISTS documents_blocks_search_index ON documents_blocks
    USING GIN (to_tsvector('simple', COALESCE(text_content, '')));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS documents_blocks_search_index;
DROP INDEX IF EXISTS documents_name_search_index;
-- +goose StatementEnd
