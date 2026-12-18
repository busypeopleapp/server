-- +goose Up
-- +goose StatementBegin

-- Labels (internal/pkg/labels): a category and a value, written
-- `category::value`. A project's categories label its tasks; the
-- workspace's (project NULL) label its pages.
--
-- Names and short names follow the package's rules (1 to 16 characters,
-- short names 1 to 5), checked in app code; both are unique in their
-- scope whatever their case. `priority` goes from 0 (first) to 5 (last).
-- `multiple` lets an item have several values of the category.
CREATE TABLE IF NOT EXISTS labels_keys
(
    id          UUID        NOT NULL DEFAULT uuidv7(),
    workspace   UUID        NOT NULL,
    project     UUID        NULL,
    name        TEXT        NOT NULL,
    short       TEXT        NULL,
    description TEXT        NULL,
    color       TEXT        NOT NULL DEFAULT '#6b7280',
    priority    SMALLINT    NOT NULL DEFAULT 3,
    multiple    BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE labels_keys ADD CONSTRAINT labels_keys_pk PRIMARY KEY (id);

ALTER TABLE labels_keys
    ADD CONSTRAINT labels_keys_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE labels_keys
    ADD CONSTRAINT labels_keys_project_fk
        FOREIGN KEY (project) REFERENCES projects(id) ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE labels_keys ADD CONSTRAINT labels_keys_priority_check CHECK (priority BETWEEN 0 AND 5);

CREATE UNIQUE INDEX IF NOT EXISTS labels_keys_name_unique
    ON labels_keys(workspace, project, LOWER(name)) NULLS NOT DISTINCT;
CREATE UNIQUE INDEX IF NOT EXISTS labels_keys_short_unique
    ON labels_keys(workspace, project, LOWER(short)) NULLS NOT DISTINCT
    WHERE short IS NOT NULL;
-- A project's categories, by id lookups aside.
CREATE INDEX IF NOT EXISTS labels_keys_project_index ON labels_keys(project) WHERE project IS NOT NULL;

-- The values of a category. `position` orders them in their category,
-- from 0; the unique constraint is deferrable so moves can shift them.
CREATE TABLE IF NOT EXISTS labels_values
(
    id          UUID        NOT NULL DEFAULT uuidv7(),
    category    UUID        NOT NULL,
    value       TEXT        NOT NULL,
    short       TEXT        NULL,
    description TEXT        NULL,
    color       TEXT        NOT NULL DEFAULT '#6b7280',
    position    INTEGER     NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE labels_values ADD CONSTRAINT labels_values_pk PRIMARY KEY (id);
-- Referenced with the category by the items' labels, so a value is
-- always stored with its own category.
ALTER TABLE labels_values ADD CONSTRAINT labels_values_id_category_unique UNIQUE (id, category);

ALTER TABLE labels_values
    ADD CONSTRAINT labels_values_category_fk
        FOREIGN KEY (category) REFERENCES labels_keys(id) ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE labels_values
    ADD CONSTRAINT labels_values_position_unique UNIQUE (category, position) DEFERRABLE INITIALLY IMMEDIATE;

CREATE UNIQUE INDEX IF NOT EXISTS labels_values_value_unique ON labels_values(category, LOWER(value));
CREATE UNIQUE INDEX IF NOT EXISTS labels_values_short_unique
    ON labels_values(category, LOWER(short)) WHERE short IS NOT NULL;

-- The labels of tasks and pages: one row per value, with its category.
CREATE TABLE IF NOT EXISTS tasks_labels
(
    task     UUID NOT NULL,
    category UUID NOT NULL,
    value    UUID NOT NULL
);

ALTER TABLE tasks_labels ADD CONSTRAINT tasks_labels_pk PRIMARY KEY (task, value);

ALTER TABLE tasks_labels
    ADD CONSTRAINT tasks_labels_task_fk
        FOREIGN KEY (task) REFERENCES tasks(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE tasks_labels
    ADD CONSTRAINT tasks_labels_value_fk
        FOREIGN KEY (value, category) REFERENCES labels_values(id, category) ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS tasks_labels_category_index ON tasks_labels(category);
CREATE INDEX IF NOT EXISTS tasks_labels_value_index ON tasks_labels(value);

CREATE TABLE IF NOT EXISTS documents_labels
(
    document UUID NOT NULL,
    category UUID NOT NULL,
    value    UUID NOT NULL
);

ALTER TABLE documents_labels ADD CONSTRAINT documents_labels_pk PRIMARY KEY (document, value);

ALTER TABLE documents_labels
    ADD CONSTRAINT documents_labels_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_labels
    ADD CONSTRAINT documents_labels_value_fk
        FOREIGN KEY (value, category) REFERENCES labels_values(id, category) ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS documents_labels_category_index ON documents_labels(category);
CREATE INDEX IF NOT EXISTS documents_labels_value_index ON documents_labels(value);

-- Refuses a second value of a single-value category on an item, as a
-- unique violation of `labels_single_value`. The category is read FOR
-- SHARE: turning `multiple` off locks it, so both cannot race.
CREATE OR REPLACE FUNCTION labels_check_single() RETURNS TRIGGER
    LANGUAGE plpgsql
AS $$
DECLARE
    item     UUID;
    several  BOOLEAN;
    existing BOOLEAN;
BEGIN
    SELECT multiple INTO several FROM labels_keys WHERE id = NEW.category FOR SHARE;
    IF several THEN
        RETURN NEW;
    END IF;
    IF TG_TABLE_NAME = 'tasks_labels' THEN
        item := NEW.task;
        SELECT EXISTS (
            SELECT 1 FROM tasks_labels l WHERE l.task = item AND l.category = NEW.category AND l.value <> NEW.value
        ) INTO existing;
    ELSE
        item := NEW.document;
        SELECT EXISTS (
            SELECT 1 FROM documents_labels l WHERE l.document = item AND l.category = NEW.category AND l.value <> NEW.value
        ) INTO existing;
    END IF;
    IF existing THEN
        RAISE EXCEPTION 'one value only for this category'
            USING ERRCODE = 'unique_violation', CONSTRAINT = 'labels_single_value';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER tasks_labels_single
    BEFORE INSERT OR UPDATE ON tasks_labels
    FOR EACH ROW EXECUTE FUNCTION labels_check_single();
CREATE TRIGGER documents_labels_single
    BEFORE INSERT OR UPDATE ON documents_labels
    FOR EACH ROW EXECUTE FUNCTION labels_check_single();

-- Whether an item with these categories and values matches a filter, as
-- the labels package encodes it (see its README):
--   {"op": "and" | "or", "args": [filter, ...]}
--   {"op": "not", "arg": filter}
--   {"op": "set" | "unset", "category": category}
--   {"op": "any" | "none", "category": category, "values": [value, ...]}
-- `none` needs the category set. A NULL filter matches everything.
CREATE OR REPLACE FUNCTION labels_match(categories UUID[], vals UUID[], filter JSONB) RETURNS BOOLEAN
    LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE
AS $$
DECLARE
    arg JSONB;
BEGIN
    IF filter IS NULL THEN
        RETURN TRUE;
    END IF;
    categories := COALESCE(categories, '{}');
    vals := COALESCE(vals, '{}');
    CASE filter->>'op'
        WHEN 'and' THEN
            FOR arg IN SELECT jsonb_array_elements(filter->'args') LOOP
                IF NOT public.labels_match(categories, vals, arg) THEN
                    RETURN FALSE;
                END IF;
            END LOOP;
            RETURN TRUE;
        WHEN 'or' THEN
            FOR arg IN SELECT jsonb_array_elements(filter->'args') LOOP
                IF public.labels_match(categories, vals, arg) THEN
                    RETURN TRUE;
                END IF;
            END LOOP;
            RETURN FALSE;
        WHEN 'not' THEN
            RETURN NOT public.labels_match(categories, vals, filter->'arg');
        WHEN 'set' THEN
            RETURN (filter->>'category')::UUID = ANY(categories);
        WHEN 'unset' THEN
            RETURN NOT (filter->>'category')::UUID = ANY(categories);
        WHEN 'any' THEN
            RETURN vals && ARRAY(SELECT jsonb_array_elements_text(filter->'values')::UUID);
        WHEN 'none' THEN
            RETURN (filter->>'category')::UUID = ANY(categories)
                AND NOT vals && ARRAY(SELECT jsonb_array_elements_text(filter->'values')::UUID);
        ELSE
            RAISE EXCEPTION 'labels_match: unknown operator %', filter->>'op';
    END CASE;
END;
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS labels_match(UUID[], UUID[], JSONB);
DROP TABLE IF EXISTS documents_labels;
DROP TABLE IF EXISTS tasks_labels;
DROP FUNCTION IF EXISTS labels_check_single();
DROP TABLE IF EXISTS labels_values;
DROP TABLE IF EXISTS labels_keys;
-- +goose StatementEnd
