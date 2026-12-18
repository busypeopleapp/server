-- +goose Up
-- +goose StatementBegin

-- Task descriptions move from a plain TEXT column to a reference to
-- an internal document, so descriptions get the same TipTap /
-- ProseMirror block model as any other document. The reference is
-- nullable — a task without a description has `description_document =
-- NULL` and no doc row.
--
-- Cascade-on-delete: when the task is dropped, its description doc
-- (versions + version-block links) cascades. Blocks themselves
-- remain (FK is RESTRICT) and are cleaned up out-of-band.

ALTER TABLE tasks DROP COLUMN description;

ALTER TABLE tasks ADD COLUMN description_document UUID NULL;

ALTER TABLE tasks
    ADD CONSTRAINT tasks_description_document_fk
        FOREIGN KEY (description_document) REFERENCES documents(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE tasks DROP CONSTRAINT tasks_description_document_fk;
ALTER TABLE tasks DROP COLUMN description_document;
ALTER TABLE tasks ADD COLUMN description TEXT NOT NULL DEFAULT '';

-- +goose StatementEnd
