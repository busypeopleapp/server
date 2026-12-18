-- +goose Up
-- +goose StatementBegin
-- The properties of pages (internal/pkg/documents): a status, a review date
-- (the page is verified until then), reviewers, and tags of the workspace.
CREATE TYPE document_status AS ENUM ('draft', 'in_progress', 'in_review', 'published', 'archived');

CREATE TABLE IF NOT EXISTS documents_properties
(
    document        UUID            NOT NULL,
    status          document_status NULL,
    review_date     DATE            NULL,
    -- review_notified is the review date its reviewers were told about.
    review_notified DATE            NULL,
    updated_at      TIMESTAMPTZ     NOT NULL DEFAULT NOW(),
    updated_by      UUID            NULL
);

ALTER TABLE documents_properties ADD CONSTRAINT documents_properties_pk PRIMARY KEY (document);

ALTER TABLE documents_properties
    ADD CONSTRAINT documents_properties_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_properties
    ADD CONSTRAINT documents_properties_updated_by_fk
        FOREIGN KEY (updated_by) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;

-- The pages whose review is due and not notified yet.
CREATE INDEX IF NOT EXISTS documents_properties_review_index ON documents_properties(review_date)
    WHERE review_date IS NOT NULL;

CREATE TABLE IF NOT EXISTS documents_reviewers
(
    document UUID NOT NULL,
    "user"   UUID NOT NULL
);

ALTER TABLE documents_reviewers ADD CONSTRAINT documents_reviewers_pk PRIMARY KEY (document, "user");

ALTER TABLE documents_reviewers
    ADD CONSTRAINT documents_reviewers_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_reviewers
    ADD CONSTRAINT documents_reviewers_user_fk
        FOREIGN KEY ("user") REFERENCES users(id) ON UPDATE CASCADE ON DELETE CASCADE;

-- The tags of a workspace's pages: a name, unique in the workspace
-- whatever its case, and a colour of the palette.
CREATE TABLE IF NOT EXISTS documents_tags
(
    id         UUID        NOT NULL DEFAULT uuidv7(),
    workspace  UUID        NOT NULL,
    name       TEXT        NOT NULL,
    color      TEXT        NOT NULL DEFAULT 'gray',
    created_by UUID        NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_tags ADD CONSTRAINT documents_tags_pk PRIMARY KEY (id);
ALTER TABLE documents_tags ADD CONSTRAINT documents_tags_workspace_id_unique UNIQUE (workspace, id);
ALTER TABLE documents_tags ADD CONSTRAINT documents_tags_name_check CHECK (char_length(name) BETWEEN 1 AND 50);

ALTER TABLE documents_tags
    ADD CONSTRAINT documents_tags_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_tags
    ADD CONSTRAINT documents_tags_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;

CREATE UNIQUE INDEX IF NOT EXISTS documents_tags_name_unique ON documents_tags(workspace, LOWER(name));

CREATE TABLE IF NOT EXISTS documents_tagged
(
    document UUID NOT NULL,
    tag      UUID NOT NULL
);

ALTER TABLE documents_tagged ADD CONSTRAINT documents_tagged_pk PRIMARY KEY (document, tag);

ALTER TABLE documents_tagged
    ADD CONSTRAINT documents_tagged_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_tagged
    ADD CONSTRAINT documents_tagged_tag_fk
        FOREIGN KEY (tag) REFERENCES documents_tags(id) ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS documents_tagged_tag_index ON documents_tagged(tag);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_tagged;
DROP TABLE IF EXISTS documents_tags;
DROP TABLE IF EXISTS documents_reviewers;
DROP TABLE IF EXISTS documents_properties;
DROP TYPE IF EXISTS document_status;
-- +goose StatementEnd
