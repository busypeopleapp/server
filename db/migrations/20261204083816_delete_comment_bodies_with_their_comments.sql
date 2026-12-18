-- +goose Up
-- +goose StatementBegin

-- A comment's body is a document of its own (the `comment` profile), which
-- the comment references. Deleting a comment, directly or through a
-- cascade (its thread, page, task, project or workspace deleted), left its
-- body behind: the trigger deletes it with its comment. A body deleted
-- first deletes its comment (documents_comments_body_fk), and the trigger
-- then finds nothing to delete.
CREATE OR REPLACE FUNCTION documents_comments_delete_body() RETURNS TRIGGER
    LANGUAGE plpgsql
AS $$
BEGIN
    DELETE FROM documents WHERE id = OLD.body;
    RETURN NULL;
END;
$$;

CREATE TRIGGER documents_comments_body_delete
    AFTER DELETE ON documents_comments
    FOR EACH ROW EXECUTE FUNCTION documents_comments_delete_body();

-- The bodies already left behind.
DELETE FROM documents d
WHERE d.profile = 'comment'
  AND NOT EXISTS (SELECT 1 FROM documents_comments c WHERE c.body = d.id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS documents_comments_body_delete ON documents_comments;
DROP FUNCTION IF EXISTS documents_comments_delete_body();
-- +goose StatementEnd
