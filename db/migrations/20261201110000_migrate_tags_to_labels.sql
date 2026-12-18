-- +goose Up
-- +goose StatementBegin

-- Task tags become labels (internal/pkg/labels): each project with tags
-- gets a `tag` category (several values allowed, priority 3, grey) whose
-- values are its tags, keeping their ids, colors and descriptions, ordered
-- by the tags' priority then name. Task tags become task labels, and board
-- tag filters `tag::[...]` label filters. The tag tables stay until the code
-- using them is gone.
--
-- Tag names are made valid label names: spaces become `-`, other
-- characters a name cannot hold are removed, a leading `-`, `_` or `.` is
-- dropped, and names are cut to 16 characters, then lose a trailing `-`,
-- `_` or `.`. A name left empty becomes `tag`; a name already used in the
-- project gets `-2`, `-3`... (cut to fit).
-- Colors that are not `#rrggbb` become the default grey.
CREATE TABLE IF NOT EXISTS labels_migrated_tags
(
    project  UUID NOT NULL,
    category UUID NOT NULL
);

DO $$
DECLARE
    p           RECORD;
    t           RECORD;
    category_id UUID;
    base        TEXT;
    candidate   TEXT;
    n           INTEGER;
    pos         INTEGER;
BEGIN
    FOR p IN
        SELECT DISTINCT pt.project, pr.workspace
        FROM projects_tags pt
        JOIN projects pr ON pr.id = pt.project
    LOOP
        category_id := uuidv7();
        INSERT INTO labels_keys (id, workspace, project, name, priority, multiple)
        VALUES (category_id, p.workspace, p.project, 'tag', 3, TRUE);
        INSERT INTO labels_migrated_tags (project, category) VALUES (p.project, category_id);

        pos := 0;
        FOR t IN
            SELECT * FROM projects_tags WHERE project = p.project ORDER BY priority, LOWER(name), id
        LOOP
            base := NORMALIZE(BTRIM(t.name), NFC);
            base := REGEXP_REPLACE(base, '\s+', '-', 'g');
            base := REGEXP_REPLACE(base, '[^[:alnum:]_.-]', '', 'g');
            base := REGEXP_REPLACE(base, '^[^[:alnum:]]+', '');
            base := RTRIM(LEFT(base, 16), '-_.');
            IF base = '' THEN
                base := 'tag';
            END IF;
            candidate := base;
            n := 1;
            WHILE EXISTS (
                SELECT 1 FROM labels_values WHERE category = category_id AND LOWER(value) = LOWER(candidate)
            ) LOOP
                n := n + 1;
                candidate := RTRIM(LEFT(base, 16 - LENGTH('-' || n)), '-_.') || '-' || n;
            END LOOP;

            INSERT INTO labels_values (id, category, value, description, color, position)
            VALUES (
                t.id,
                category_id,
                candidate,
                NULLIF(LEFT(BTRIM(t.description), 1024), ''),
                CASE WHEN t.color ~ '^#[0-9a-fA-F]{6}$' THEN LOWER(t.color) ELSE '#6b7280' END,
                pos
            );
            pos := pos + 1;
        END LOOP;
    END LOOP;
END;
$$;

INSERT INTO tasks_labels (task, category, value)
SELECT tt.task, v.category, v.id
FROM tasks_tags tt
JOIN labels_values v ON v.id = tt.tag;

-- A board's label filter, as the labels package stores it (ids); NULL for
-- none.
ALTER TABLE projects_boards ADD COLUMN labels JSONB NULL;

UPDATE projects_boards b
SET labels = JSONB_BUILD_OBJECT('op', 'any', 'category', m.category, 'values', TO_JSONB(b.tags))
FROM labels_migrated_tags m
WHERE m.project = b.project AND CARDINALITY(b.tags) > 0;

DROP TABLE labels_migrated_tags;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE projects_boards DROP COLUMN IF EXISTS labels;
-- The categories this migration made: named tag in projects that have
-- tags, their values being tags.
DELETE FROM labels_keys k
WHERE k.project IS NOT NULL
  AND k.name = 'tag'
  AND EXISTS (SELECT 1 FROM labels_values v JOIN projects_tags t ON t.id = v.id WHERE v.category = k.id);
-- +goose StatementEnd
