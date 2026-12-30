-- +goose Up
-- +goose StatementBegin
-- A reminder set by a member (internal/pkg/documents) has a short note, its
-- title (140 characters at most, checked by the server), and maybe a
-- description. The table still takes notes of 1000 characters: a server of
-- the version before may run meanwhile.
ALTER TABLE documents_reminders ADD COLUMN description TEXT NULL;

ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_description_check CHECK (
        description IS NULL
        OR (note IS NOT NULL AND source IN ('chat', 'note') AND char_length(description) BETWEEN 1 AND 4000)
    );
-- +goose StatementEnd

-- +goose StatementBegin
-- Splits the longer notes as documents.SplitReminderNote does: at the end of
-- the first line, else of the last sentence that fits (20 characters at
-- least), else between two words, with an ellipsis and the whole text as the
-- description. It is dropped with the session.
CREATE FUNCTION pg_temp.split_reminder_note(raw TEXT, OUT title TEXT, OUT rest TEXT)
LANGUAGE plpgsql AS $$
DECLARE
    clean TEXT := BTRIM(REPLACE(raw, E'\r\n', E'\n'), E' \t\n\r');
    line TEXT := BTRIM(SPLIT_PART(clean, E'\n', 1), E' \t\n\r');
    head TEXT;
BEGIN
    IF POSITION(E'\n' IN clean) > 0 AND char_length(line) <= 140 THEN
        title := line;
        rest := BTRIM(SUBSTR(clean, POSITION(E'\n' IN clean)), E' \t\n\r');
        RETURN;
    END IF;
    clean := BTRIM(REGEXP_REPLACE(clean, '[ \t\r\n]+', ' ', 'g'));
    title := SUBSTRING(LEFT(clean, 141) FROM '^(.{19,}[.!?]) ');
    IF title IS NOT NULL THEN
        rest := BTRIM(SUBSTR(clean, char_length(title) + 1));
        RETURN;
    END IF;
    -- 139 characters and a space: room for the ellipsis.
    head := SUBSTRING(LEFT(clean, 140) FROM '^(.+) ');
    title := RTRIM(COALESCE(head, LEFT(clean, 139)), ' .,;:!?-') || '…';
    rest := BTRIM(REPLACE(raw, E'\r\n', E'\n'), E' \t\n\r');
END
$$;

UPDATE documents_reminders r
SET note = s.title, description = s.rest
FROM documents_reminders o, LATERAL pg_temp.split_reminder_note(o.note) s
WHERE r.id = o.id AND char_length(o.note) > 140 AND s.title <> '' AND s.rest <> '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Puts the descriptions back in the notes, cut at 1000 characters.
ALTER TABLE documents_reminders DROP CONSTRAINT IF EXISTS documents_reminders_description_check;
UPDATE documents_reminders
SET note = LEFT(CASE WHEN note LIKE '%…' THEN description ELSE note || E'\n' || description END, 1000)
WHERE description IS NOT NULL;
ALTER TABLE documents_reminders DROP COLUMN IF EXISTS description;
-- +goose StatementEnd
