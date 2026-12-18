-- +goose Up
-- Every task and milestone now has a description document: the server
-- creates one with them, and PATCH no longer sets it. Give the older
-- ones an empty description (a document without versions, as a new
-- description without content).
CREATE TEMPORARY TABLE backfill_descriptions ON COMMIT DROP AS
SELECT t.id AS task, NULL::UUID AS milestone, uuidv7() AS document, p.workspace, t.project, t.created_by,
       'task_description'::document_profile AS profile
FROM tasks t
JOIN projects p ON p.id = t.project
WHERE t.description_document IS NULL
UNION ALL
SELECT NULL, m.id, uuidv7(), p.workspace, m.project, NULL, 'milestone_description'::document_profile
FROM projects_milestones m
JOIN projects p ON p.id = m.project
WHERE m.description_document IS NULL;

INSERT INTO documents (id, workspace, "rank", profile, name, project, created_by)
SELECT document, workspace, '', profile, profile::TEXT, project, created_by
FROM backfill_descriptions;

UPDATE tasks t
SET description_document = b.document
FROM backfill_descriptions b
WHERE b.task = t.id;

UPDATE projects_milestones m
SET description_document = b.document
FROM backfill_descriptions b
WHERE b.milestone = m.id;

-- +goose Down
-- The backfilled descriptions are kept: they are indistinguishable from
-- descriptions created without content.
SELECT 1;
