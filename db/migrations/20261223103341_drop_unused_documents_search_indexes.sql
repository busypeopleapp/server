-- +goose Up
-- +goose StatementBegin
-- Page search (SearchDocuments) never used these indexes: it matches the
-- text of each page's latest version, page by page. It now ignores accents
-- (`search_unaccent`), which they don't, so they go rather than slow down
-- each write for nothing.
DROP INDEX IF EXISTS documents_blocks_search_index;
DROP INDEX IF EXISTS documents_name_search_index;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS documents_name_search_index ON documents USING GIN (to_tsvector('simple', name));
CREATE INDEX IF NOT EXISTS documents_blocks_search_index ON documents_blocks
    USING GIN (to_tsvector('simple', COALESCE(text_content, '')));
-- +goose StatementEnd
