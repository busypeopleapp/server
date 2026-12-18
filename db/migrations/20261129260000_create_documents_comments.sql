-- +goose Up
-- +goose StatementBegin
-- Comment threads of pages (internal/pkg/documents). A thread is anchored
-- in the page's text by `comment` marks naming it; it keeps the block and
-- the text it was opened on. Each comment's body is a document of the
-- `comment` profile, versioned like any other.
CREATE TABLE IF NOT EXISTS documents_threads
(
    id          UUID        NOT NULL DEFAULT uuidv7(),
    workspace   UUID        NOT NULL,
    document    UUID        NOT NULL,
    block       UUID        NULL,
    quote       TEXT        NULL,
    created_by  UUID        NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at TIMESTAMPTZ NULL,
    resolved_by UUID        NULL
);

ALTER TABLE documents_threads ADD CONSTRAINT documents_threads_pk PRIMARY KEY (id);
ALTER TABLE documents_threads ADD CONSTRAINT documents_threads_quote_check CHECK (char_length(quote) <= 1000);

ALTER TABLE documents_threads
    ADD CONSTRAINT documents_threads_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_threads
    ADD CONSTRAINT documents_threads_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_threads
    ADD CONSTRAINT documents_threads_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE documents_threads
    ADD CONSTRAINT documents_threads_resolved_by_fk
        FOREIGN KEY (resolved_by) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS documents_threads_document_index ON documents_threads(document, created_at);

CREATE TABLE IF NOT EXISTS documents_comments
(
    id         UUID        NOT NULL DEFAULT uuidv7(),
    thread     UUID        NOT NULL,
    body       UUID        NOT NULL,
    author     UUID        NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    edited_at  TIMESTAMPTZ NULL,
    deleted_at TIMESTAMPTZ NULL
);

ALTER TABLE documents_comments ADD CONSTRAINT documents_comments_pk PRIMARY KEY (id);
ALTER TABLE documents_comments ADD CONSTRAINT documents_comments_body_unique UNIQUE (body);

ALTER TABLE documents_comments
    ADD CONSTRAINT documents_comments_thread_fk
        FOREIGN KEY (thread) REFERENCES documents_threads(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_comments
    ADD CONSTRAINT documents_comments_body_fk
        FOREIGN KEY (body) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_comments
    ADD CONSTRAINT documents_comments_author_fk
        FOREIGN KEY (author) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS documents_comments_thread_index ON documents_comments(thread, created_at);

-- A comment's body, like a page, belongs to no project.
ALTER TABLE documents DROP CONSTRAINT IF EXISTS documents_project_check;
ALTER TABLE documents
    ADD CONSTRAINT documents_project_check CHECK ((profile IN ('page', 'comment')) = (project IS NULL));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM documents WHERE profile = 'comment';
ALTER TABLE documents DROP CONSTRAINT IF EXISTS documents_project_check;
ALTER TABLE documents ADD CONSTRAINT documents_project_check CHECK ((profile = 'page') = (project IS NULL));
DROP TABLE IF EXISTS documents_comments;
DROP TABLE IF EXISTS documents_threads;
-- +goose StatementEnd
