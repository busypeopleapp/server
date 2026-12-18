-- +goose Up
-- +goose StatementBegin
-- A reminder is of a page (mention, todo: a document, no chat, no note), of
-- a chat (a chat, no document, maybe a note), or alone (note: neither, a
-- note).
ALTER TABLE documents_reminders DROP CONSTRAINT IF EXISTS documents_reminders_target_check;
ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_target_check CHECK (
        CASE source
            WHEN 'chat' THEN chat IS NOT NULL AND document IS NULL
            WHEN 'note' THEN chat IS NULL AND document IS NULL AND message IS NULL AND note IS NOT NULL
            ELSE chat IS NULL AND document IS NOT NULL AND note IS NULL
        END
        AND (note IS NULL OR char_length(note) BETWEEN 1 AND 1000)
    );
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM documents_reminders WHERE source = 'note';
ALTER TABLE documents_reminders DROP CONSTRAINT IF EXISTS documents_reminders_target_check;
ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_target_check CHECK (
        (source = 'chat') = (chat IS NOT NULL)
        AND (source = 'chat') = (document IS NULL)
        AND (note IS NULL OR (source = 'chat' AND char_length(note) BETWEEN 1 AND 1000))
    );
-- +goose StatementEnd
