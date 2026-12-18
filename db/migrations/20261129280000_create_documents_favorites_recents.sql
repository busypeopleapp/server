-- +goose Up
-- +goose StatementBegin
-- Members' favorite pages, and the pages they opened lately
-- (internal/pkg/documents).
CREATE TABLE IF NOT EXISTS documents_favorites
(
    "user"     UUID        NOT NULL,
    document   UUID        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_favorites ADD CONSTRAINT documents_favorites_pk PRIMARY KEY ("user", document);
ALTER TABLE documents_favorites
    ADD CONSTRAINT documents_favorites_user_fk
        FOREIGN KEY ("user") REFERENCES users(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_favorites
    ADD CONSTRAINT documents_favorites_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;

CREATE TABLE IF NOT EXISTS documents_recents
(
    "user"    UUID        NOT NULL,
    document  UUID        NOT NULL,
    opened_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_recents ADD CONSTRAINT documents_recents_pk PRIMARY KEY ("user", document);
ALTER TABLE documents_recents
    ADD CONSTRAINT documents_recents_user_fk
        FOREIGN KEY ("user") REFERENCES users(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_recents
    ADD CONSTRAINT documents_recents_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS documents_recents_user_index ON documents_recents("user", opened_at DESC);
-- The trash, oldest first, for its purge.
CREATE INDEX IF NOT EXISTS documents_trashed_index ON documents(trashed_at) WHERE trashed_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS documents_folders_trashed_index ON documents_folders(trashed_at) WHERE trashed_at IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS documents_folders_trashed_index;
DROP INDEX IF EXISTS documents_trashed_index;
DROP TABLE IF EXISTS documents_recents;
DROP TABLE IF EXISTS documents_favorites;
-- +goose StatementEnd
