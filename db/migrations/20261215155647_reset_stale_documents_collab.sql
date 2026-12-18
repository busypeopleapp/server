-- +goose Up
-- +goose StatementBegin
-- A version saved outside co-editing (an AI app's update_document, a
-- restore, ...) left the co-editing state on its older snapshot until the
-- next push: editors loaded the content before it. Saves now reset the
-- state themselves; this resets the ones left behind, as they do.
UPDATE documents_collab c
SET
    version          = c.version + 1,
    base_version     = c.version + 1,
    snapshot_version = v.latest,
    snapshot_steps   = c.version + 1,
    updated_at       = NOW()
FROM (SELECT document, MAX(version) AS latest FROM documents_versions GROUP BY document) v
WHERE v.document = c.document AND c.snapshot_version < v.latest;

DELETE FROM documents_steps s
USING documents_collab c
WHERE c.document = s.document AND s.version <= c.base_version;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- The steps dropped were already superseded: nothing to undo.
SELECT 1;
-- +goose StatementEnd
