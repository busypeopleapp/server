--
-- Labels (internal/pkg/labels): categories (`labels_keys`), their values
-- (`labels_values`) and the labels of tasks and pages. See the create
-- migration for the column semantics.
--

-- name: SelectLabelKeys :many
--
-- The categories of a scope, by priority then name: a project's (@project
-- set) with its group's, a group's (@project_group set), or the
-- workspace's pages' (both NULL). @workspace is used for the pages only.
--
SELECT k.* FROM labels_keys k
WHERE CASE
    WHEN sqlc.narg(project)::UUID IS NOT NULL THEN k.project = sqlc.narg(project)::UUID
        OR k.project_group = (SELECT p.project_group FROM projects p WHERE p.id = sqlc.narg(project)::UUID)
    WHEN sqlc.narg(project_group)::UUID IS NOT NULL THEN k.project_group = sqlc.narg(project_group)::UUID
    ELSE k.workspace = sqlc.arg(workspace)::UUID AND k.project IS NULL AND k.project_group IS NULL
END
ORDER BY k.priority, LOWER(k.name), k.id;

-- name: SelectLabelValuesOfScope :many
--
-- The values of a scope's categories (see SelectLabelKeys), each
-- category's by position.
--
SELECT v.* FROM labels_values v
JOIN labels_keys k ON k.id = v.category
WHERE CASE
    WHEN sqlc.narg(project)::UUID IS NOT NULL THEN k.project = sqlc.narg(project)::UUID
        OR k.project_group = (SELECT p.project_group FROM projects p WHERE p.id = sqlc.narg(project)::UUID)
    WHEN sqlc.narg(project_group)::UUID IS NOT NULL THEN k.project_group = sqlc.narg(project_group)::UUID
    ELSE k.workspace = sqlc.arg(workspace)::UUID AND k.project IS NULL AND k.project_group IS NULL
END
ORDER BY v.category, v.position;

-- name: SelectLabelsProjectGroup :one
--
-- The group of a project whose categories are read: a project's scope
-- also reads its group's categories.
--
SELECT project_group FROM projects WHERE id = $1;

-- name: LockLabelsProject :one
--
-- Locks a project against a concurrent move (which locks it FOR UPDATE)
-- while one of its category names is checked against its group's, and
-- returns its group.
--
SELECT project_group FROM projects WHERE id = $1 FOR KEY SHARE;

-- name: LockLabelsProjectGroup :one
--
-- Locks a project group while a category name is checked across its
-- scope and its projects'.
--
SELECT id FROM projects_groups WHERE id = $1 FOR NO KEY UPDATE;

-- name: SelectLabelKeyNamesUsed :one
--
-- Whether a category name (@name) or short name (@short), when set, is
-- already used, whatever its case, by another category (not @exclude)
-- across the scopes of a group: the group's own categories, or with
-- @of_projects the categories of its projects.
--
SELECT
    COALESCE(BOOL_OR(LOWER(k.name) = LOWER(sqlc.narg(name)::TEXT)), FALSE)::BOOLEAN AS name_used,
    COALESCE(BOOL_OR(LOWER(k.short) = LOWER(sqlc.narg(short)::TEXT)), FALSE)::BOOLEAN AS short_used
FROM labels_keys k
WHERE k.id IS DISTINCT FROM sqlc.narg(exclude)::UUID
  AND CASE WHEN sqlc.arg(of_projects)::BOOLEAN
      THEN k.project IN (SELECT p.id FROM projects p WHERE p.project_group = sqlc.arg(project_group)::UUID)
      ELSE k.project_group = sqlc.arg(project_group)::UUID
  END;

-- name: SelectLabelKey :one
SELECT * FROM labels_keys WHERE id = $1;

-- name: SelectLabelKeyForUpdate :one
--
-- Locks a category: value inserts, moves and deletes, and turning
-- `multiple` off, take this lock first.
--
SELECT * FROM labels_keys WHERE id = $1 FOR UPDATE;

-- name: InsertLabelKey :one
--
-- A project's or a group's category takes its workspace.
--
INSERT INTO labels_keys (workspace, project, project_group, name, short, description, color, priority, multiple)
VALUES (
    COALESCE(
        (SELECT p.workspace FROM projects p WHERE p.id = sqlc.narg(project)::UUID),
        (SELECT g.workspace FROM projects_groups g WHERE g.id = sqlc.narg(project_group)::UUID),
        sqlc.arg(workspace)::UUID
    ),
    sqlc.narg(project)::UUID,
    sqlc.narg(project_group)::UUID,
    sqlc.arg(name)::TEXT,
    sqlc.narg(short)::TEXT,
    sqlc.narg(description)::TEXT,
    sqlc.arg(color)::TEXT,
    sqlc.arg(priority)::SMALLINT,
    sqlc.arg(multiple)::BOOLEAN
)
RETURNING *;

-- name: UpdateLabelKey :one
--
-- Partial update: a NULL argument means "no change"; an empty short name
-- or description removes it.
--
UPDATE labels_keys SET
    name        = COALESCE(sqlc.narg(name)::TEXT, name),
    short       = CASE WHEN sqlc.narg(short)::TEXT IS NULL THEN short ELSE NULLIF(sqlc.narg(short)::TEXT, '') END,
    description = CASE
        WHEN sqlc.narg(description)::TEXT IS NULL THEN description
        ELSE NULLIF(sqlc.narg(description)::TEXT, '')
    END,
    color       = COALESCE(sqlc.narg(color)::TEXT, color),
    priority    = COALESCE(sqlc.narg(priority)::SMALLINT, priority),
    multiple    = COALESCE(sqlc.narg(multiple)::BOOLEAN, multiple),
    updated_at  = NOW()
WHERE id = sqlc.arg(id)::UUID
RETURNING *;

-- name: DeleteLabelKey :execrows
--
-- Deletes a category, its values and the labels using them (FK cascade).
--
DELETE FROM labels_keys WHERE id = $1;

-- name: HasLabelKeySeveralValues :one
--
-- Whether an item (task or page) has several values of the category: it
-- cannot be made single-value then.
--
SELECT EXISTS (
    SELECT 1 FROM tasks_labels WHERE category = sqlc.arg(category)::UUID GROUP BY task HAVING COUNT(1) > 1
) OR EXISTS (
    SELECT 1 FROM documents_labels WHERE category = sqlc.arg(category)::UUID GROUP BY document HAVING COUNT(1) > 1
) AS several;

-- name: SelectLabelValuesOfCategory :many
SELECT * FROM labels_values WHERE category = $1 ORDER BY position;

-- name: SelectLabelValue :one
SELECT * FROM labels_values WHERE id = $1;

-- name: InsertLabelValue :one
--
-- Adds a value last in its category. The category is locked
-- (SelectLabelKeyForUpdate) first.
--
INSERT INTO labels_values (category, value, short, description, color, position)
VALUES (
    sqlc.arg(category)::UUID,
    sqlc.arg(value)::TEXT,
    sqlc.narg(short)::TEXT,
    sqlc.narg(description)::TEXT,
    sqlc.arg(color)::TEXT,
    (SELECT COALESCE(MAX(position) + 1, 0) FROM labels_values WHERE category = sqlc.arg(category)::UUID)
)
RETURNING *;

-- name: UpdateLabelValue :one
--
-- Partial update, as UpdateLabelKey. Positions change with
-- MoveLabelValue.
--
UPDATE labels_values SET
    value       = COALESCE(sqlc.narg(value)::TEXT, value),
    short       = CASE WHEN sqlc.narg(short)::TEXT IS NULL THEN short ELSE NULLIF(sqlc.narg(short)::TEXT, '') END,
    description = CASE
        WHEN sqlc.narg(description)::TEXT IS NULL THEN description
        ELSE NULLIF(sqlc.narg(description)::TEXT, '')
    END,
    color       = COALESCE(sqlc.narg(color)::TEXT, color),
    updated_at  = NOW()
WHERE id = sqlc.arg(id)::UUID
RETURNING *;

-- name: MoveLabelValue :exec
--
-- Moves a value from @from to @to in its category, shifting the values
-- in between. One statement: the deferrable unique position is checked
-- at its end. The category is locked first.
--
UPDATE labels_values SET
    position = CASE
        WHEN id = sqlc.arg(id)::UUID THEN sqlc.arg(to_position)::INT
        WHEN sqlc.arg(to_position)::INT < sqlc.arg(from_position)::INT THEN position + 1
        ELSE position - 1
    END,
    updated_at = NOW()
WHERE category = sqlc.arg(category)::UUID
  AND position BETWEEN LEAST(sqlc.arg(from_position)::INT, sqlc.arg(to_position)::INT)
                   AND GREATEST(sqlc.arg(from_position)::INT, sqlc.arg(to_position)::INT);

-- name: DeleteLabelValue :execrows
--
-- Deletes a value and the labels using it (FK cascade). The values after
-- it move up with CloseLabelValueGap.
--
DELETE FROM labels_values WHERE id = $1;

-- name: CloseLabelValueGap :exec
UPDATE labels_values SET position = position - 1, updated_at = NOW()
WHERE category = sqlc.arg(category)::UUID AND position > sqlc.arg(position)::INT;

-- name: SelectTasksLabels :many
--
-- The labels of tasks, each task's by category priority, then value
-- position.
--
SELECT l.task, l.category, l.value
FROM tasks_labels l
JOIN labels_keys k ON k.id = l.category
JOIN labels_values v ON v.id = l.value
WHERE l.task = ANY(sqlc.arg(tasks)::UUID[])
ORDER BY l.task, k.priority, LOWER(k.name), k.id, v.position;

-- name: DeleteTaskLabels :exec
DELETE FROM tasks_labels WHERE task = $1;

-- name: InsertTaskLabels :exec
INSERT INTO tasks_labels (task, category, value)
SELECT sqlc.arg(task)::UUID, UNNEST(sqlc.arg(keys)::UUID[]), UNNEST(sqlc.arg(vals)::UUID[]);

-- name: SelectDocumentsLabels :many
--
-- The labels of pages, as SelectTasksLabels.
--
SELECT l.document, l.category, l.value
FROM documents_labels l
JOIN labels_keys k ON k.id = l.category
JOIN labels_values v ON v.id = l.value
WHERE l.document = ANY(sqlc.arg(documents)::UUID[])
ORDER BY l.document, k.priority, LOWER(k.name), k.id, v.position;

-- name: DeleteDocumentLabels :exec
DELETE FROM documents_labels WHERE document = $1;

-- name: InsertDocumentLabels :exec
INSERT INTO documents_labels (document, category, value)
SELECT sqlc.arg(document)::UUID, UNNEST(sqlc.arg(keys)::UUID[]), UNNEST(sqlc.arg(vals)::UUID[]);

-- name: CountProjectTasksLabels :many
--
-- Label counts of a project's tasks that are not archived, for facets: per
-- value (`kind` value), the tasks having it; per category of the project
-- or of its group (`kind` unset), the tasks without any of its values.
--
WITH open_tasks AS (
    SELECT t.id FROM tasks t WHERE t.project = sqlc.arg(project)::UUID AND t.archived_at IS NULL
)
SELECT 'value'::TEXT AS kind, l.value AS id, COUNT(1)::BIGINT AS items
FROM tasks_labels l
JOIN open_tasks t ON t.id = l.task
GROUP BY l.value
UNION ALL
SELECT 'unset'::TEXT AS kind, k.id AS id, (
    SELECT COUNT(1) FROM open_tasks t
    WHERE NOT EXISTS (SELECT 1 FROM tasks_labels l WHERE l.task = t.id AND l.category = k.id)
)::BIGINT AS items
FROM labels_keys k
WHERE k.project = sqlc.arg(project)::UUID
   OR k.project_group = (SELECT p.project_group FROM projects p WHERE p.id = sqlc.arg(project)::UUID);

-- name: CountProjectGroupTasksLabels :many
--
-- Label counts of a group's categories over the tasks, not archived, of
-- some of its projects (@projects, those the reader sees), as
-- CountProjectTasksLabels.
--
WITH open_tasks AS (
    SELECT t.id FROM tasks t
    JOIN projects p ON p.id = t.project
    WHERE t.project = ANY(sqlc.arg(projects)::UUID[])
      AND p.project_group = sqlc.arg(project_group)::UUID
      AND t.archived_at IS NULL
),
group_keys AS (
    SELECT k.id FROM labels_keys k WHERE k.project_group = sqlc.arg(project_group)::UUID
)
SELECT 'value'::TEXT AS kind, l.value AS id, COUNT(1)::BIGINT AS items
FROM tasks_labels l
JOIN open_tasks t ON t.id = l.task
JOIN group_keys k ON k.id = l.category
GROUP BY l.value
UNION ALL
SELECT 'unset'::TEXT AS kind, k.id AS id, (
    SELECT COUNT(1) FROM open_tasks t
    WHERE NOT EXISTS (SELECT 1 FROM tasks_labels l WHERE l.task = t.id AND l.category = k.id)
)::BIGINT AS items
FROM group_keys k;

-- name: SelectProjectsLabelKeys :many
--
-- The categories of several projects, their groups' included, each
-- project's (@projects) by priority then name. A group's category comes
-- once per project of the group asked for, with that project as `owner`.
--
SELECT p.id AS owner, sqlc.embed(k)
FROM projects p
JOIN labels_keys k ON k.project = p.id OR k.project_group = p.project_group
WHERE p.id = ANY(sqlc.arg(projects)::UUID[])
ORDER BY p.id, k.priority, LOWER(k.name), k.id;

-- name: SelectProjectsLabelValues :many
--
-- The values of several projects' categories, their groups' included,
-- each category's by position.
--
SELECT v.* FROM labels_values v
JOIN labels_keys k ON k.id = v.category
WHERE k.project = ANY(sqlc.arg(projects)::UUID[])
   OR k.project_group IN (SELECT p.project_group FROM projects p WHERE p.id = ANY(sqlc.arg(projects)::UUID[]))
ORDER BY v.category, v.position;

-- name: SelectProjectLabelsUsageInGroup :many
--
-- How a project's tasks (archived and completed included) use the
-- categories of a group: per category, the tasks having one of its
-- values, the values used, and whether a task has several of them.
--
SELECT
    l.category,
    COUNT(DISTINCT l.task)::BIGINT AS tasks,
    ARRAY_AGG(DISTINCT l.value)::UUID[] AS used_values,
    (COUNT(1) > COUNT(DISTINCT l.task))::BOOLEAN AS several
FROM tasks_labels l
JOIN tasks t ON t.id = l.task
JOIN labels_keys k ON k.id = l.category
WHERE t.project = sqlc.arg(project)::UUID AND k.project_group = sqlc.arg(project_group)::UUID
GROUP BY l.category
ORDER BY l.category;

-- name: RemapProjectTasksLabels :execrows
--
-- Moves the labels of a project's tasks to other values: @old_values[i]
-- becomes @new_values[i], of category @new_categories[i].
--
UPDATE tasks_labels l
SET category = m.new_category, value = m.new_value
FROM (
    SELECT
        UNNEST(sqlc.arg(old_values)::UUID[])     AS old_value,
        UNNEST(sqlc.arg(new_categories)::UUID[]) AS new_category,
        UNNEST(sqlc.arg(new_values)::UUID[])     AS new_value
) m
WHERE l.value = m.old_value
  AND l.task IN (SELECT t.id FROM tasks t WHERE t.project = sqlc.arg(project)::UUID);

-- name: DeleteProjectTasksLabelsOfGroup :execrows
--
-- Drops the labels a project's tasks still have of a group's categories
-- once the project left it (a label set while it was moving).
--
DELETE FROM tasks_labels l
USING tasks t, labels_keys k
WHERE t.id = l.task
  AND k.id = l.category
  AND t.project = sqlc.arg(project)::UUID
  AND k.project_group = sqlc.arg(project_group)::UUID;
