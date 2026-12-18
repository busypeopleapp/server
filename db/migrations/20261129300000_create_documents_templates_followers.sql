-- +goose Up
-- +goose StatementBegin
-- Pages flagged as templates, and the members following pages
-- (internal/pkg/documents).
CREATE TABLE IF NOT EXISTS documents_templates
(
    document   UUID        NOT NULL,
    created_by UUID        NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_templates ADD CONSTRAINT documents_templates_pk PRIMARY KEY (document);
ALTER TABLE documents_templates
    ADD CONSTRAINT documents_templates_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_templates
    ADD CONSTRAINT documents_templates_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;

CREATE TABLE IF NOT EXISTS documents_followers
(
    document   UUID        NOT NULL,
    "user"     UUID        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_followers ADD CONSTRAINT documents_followers_pk PRIMARY KEY (document, "user");
ALTER TABLE documents_followers
    ADD CONSTRAINT documents_followers_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_followers
    ADD CONSTRAINT documents_followers_user_fk
        FOREIGN KEY ("user") REFERENCES users(id) ON UPDATE CASCADE ON DELETE CASCADE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_followers;
DROP TABLE IF EXISTS documents_templates;
-- +goose StatementEnd
