-- +goose Up
-- +goose StatementBegin
-- Block lineage (internal/pkg/documents): a changed block is stored as a
-- new row; documents_blocks_lineage links it to the row it replaced, so a
-- block's history can be walked back. previous is not a foreign key: the
-- row it names may be swept once no version holds it.
CREATE TABLE IF NOT EXISTS documents_blocks_lineage
(
    block    UUID NOT NULL,
    previous UUID NOT NULL
);

ALTER TABLE documents_blocks_lineage ADD CONSTRAINT documents_blocks_lineage_pk PRIMARY KEY (block);
ALTER TABLE documents_blocks_lineage
    ADD CONSTRAINT documents_blocks_lineage_block_fk
        FOREIGN KEY (block) REFERENCES documents_blocks(id) ON UPDATE CASCADE ON DELETE CASCADE;

-- Approvals of page versions: a member approves a version, or asks for
-- changes, with a note.
CREATE TYPE document_approval_decision AS ENUM ('approved', 'changes_requested');

CREATE TABLE IF NOT EXISTS documents_approvals
(
    document   UUID                       NOT NULL,
    version    INT                        NOT NULL,
    "user"     UUID                       NOT NULL,
    decision   document_approval_decision NOT NULL,
    note       TEXT                       NULL,
    created_at TIMESTAMPTZ                NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_approvals ADD CONSTRAINT documents_approvals_pk PRIMARY KEY (document, version, "user");
ALTER TABLE documents_approvals ADD CONSTRAINT documents_approvals_note_check CHECK (char_length(note) <= 1000);

ALTER TABLE documents_approvals
    ADD CONSTRAINT documents_approvals_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_approvals
    ADD CONSTRAINT documents_approvals_user_fk
        FOREIGN KEY ("user") REFERENCES users(id) ON UPDATE CASCADE ON DELETE CASCADE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_approvals;
DROP TYPE IF EXISTS document_approval_decision;
DROP TABLE IF EXISTS documents_blocks_lineage;
-- +goose StatementEnd
