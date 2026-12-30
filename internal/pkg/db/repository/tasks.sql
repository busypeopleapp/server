-- ============================================================================
--                              tasks_statuses
-- ============================================================================
--
-- Per-project status definitions backing the kanban-style status column
-- on `tasks`. Each status carries a transition flow:
--
--   * `from_todo`      — TRUE when a task with NULL status (the
--                        implicit "todo" state) may transition into
--                        this status.
--   * `after_statuses` — list of status ids that may transition INTO
--                        this status. NULL is treated as the empty
--                        list (no allowed sources). Self-references
--                        and cross-project references are rejected
--                        by the domain layer (PG cannot FK array
--                        elements without triggers).
--
-- A status with `from_todo = FALSE` AND no `after_statuses` is
-- unreachable; the domain layer rejects creation/updates that would
-- produce that shape (`ErrUnreachableStatus`).
--

-- name: InsertTaskStatus :one
--
-- A status of a project (@project) or of a project group
-- (@project_group), one of them. The unique indexes on (project, name)
-- and (project_group, name) raise a unique violation that the domain
-- layer maps to ErrUsedStatusName.
--
INSERT INTO tasks_statuses
(
    project,
    project_group,
    name,
    from_todo,
    color,             -- nullable
    after_statuses,    -- none: an empty list
    visual_editor_x,   -- nullable
    visual_editor_y,   -- nullable
    completes
)
VALUES (
    sqlc.narg(project)::UUID,
    sqlc.narg(project_group)::UUID,
    sqlc.arg(name)::TEXT,
    sqlc.arg(from_todo)::BOOLEAN,
    sqlc.narg(color),
    COALESCE(sqlc.narg(after_statuses)::UUID[], '{}'),
    sqlc.narg(visual_editor_x)::DOUBLE PRECISION,
    sqlc.narg(visual_editor_y)::DOUBLE PRECISION,
    sqlc.arg(completes)::BOOLEAN
)
RETURNING *;

-- name: SelectTaskStatusByID :one
SELECT * FROM tasks_statuses WHERE id = $1;

-- name: SelectTaskStatuses :many
--
-- Lists the statuses of a project in creation order: its own, or its
-- group's while it inherits them (`statuses_from_group`). Not paginated —
-- typically <10 rows per project.
--
SELECT s.* FROM tasks_statuses s
WHERE s.project = sqlc.arg(project)::UUID
   OR s.project_group = (
       SELECT p.project_group FROM projects p
       WHERE p.id = sqlc.arg(project)::UUID AND p.statuses_from_group
   )
ORDER BY s.id ASC;

-- name: SelectGroupTaskStatuses :many
--
-- Lists the statuses of a project group in creation order.
--
SELECT * FROM tasks_statuses
WHERE project_group = sqlc.arg(project_group)::UUID
ORDER BY id ASC;

-- name: SelectTaskStatusOfProject :one
--
-- A status of a project's set (its own, or its group's while it inherits
-- them); no row otherwise.
--
SELECT s.* FROM tasks_statuses s
JOIN projects p ON p.id = sqlc.arg(project)::UUID
WHERE s.id = sqlc.arg(id)::UUID
  AND (s.project = p.id OR (p.statuses_from_group AND s.project_group = p.project_group));

-- name: UpdateTaskStatus :one
--
-- Partial update — every column is COALESCEd against the current
-- value, so a NULL `narg` (caller passed nil) means "no change".
-- For `after_statuses`, callers wanting to clear the list should
-- pass an empty array rather than NULL — both are semantically
-- equivalent (no allowed sources) but only the explicit empty
-- array reaches the column.
--
UPDATE tasks_statuses SET
    "name"            = COALESCE(sqlc.narg(name),                              tasks_statuses.name),
    "color"           = COALESCE(sqlc.narg(color),                             tasks_statuses.color),
    "from_todo"       = COALESCE(sqlc.narg(from_todo)::BOOLEAN,                tasks_statuses.from_todo),
    "after_statuses"  = COALESCE(sqlc.narg(after_statuses)::UUID[],            tasks_statuses.after_statuses),
    "visual_editor_x" = COALESCE(sqlc.narg(visual_editor_x)::DOUBLE PRECISION, tasks_statuses.visual_editor_x),
    "visual_editor_y" = COALESCE(sqlc.narg(visual_editor_y)::DOUBLE PRECISION, tasks_statuses.visual_editor_y),
    "completes"       = COALESCE(sqlc.narg(completes)::BOOLEAN,                tasks_statuses.completes),
    "updated_at"      = NOW()
WHERE id = $1
RETURNING *;

-- name: DeleteTaskStatus :exec
DELETE FROM tasks_statuses WHERE id = $1;

-- name: CountStatusesReferencing :one
--
-- Counts statuses (of the same project, or of the same group) whose
-- `after_statuses` list includes the given status id. Used by the
-- pre-delete gate so a status can't be removed while it's part of
-- someone else's flow.
--
SELECT COUNT(1) FROM tasks_statuses
WHERE (project = sqlc.narg(project)::UUID OR project_group = sqlc.narg(project_group)::UUID)
  AND sqlc.arg(status)::UUID = ANY(after_statuses);

-- name: SetTaskStatusAfterStatuses :exec
--
-- Sets the statuses a status comes after: a copy of a group's statuses
-- points to the copies.
--
UPDATE tasks_statuses SET after_statuses = sqlc.arg(after_statuses)::UUID[]
WHERE id = sqlc.arg(id)::UUID;

-- name: DeleteProjectTaskStatuses :many
--
-- Deletes the project's own statuses, its tasks no longer using them;
-- returns their names, in creation order.
--
WITH deleted AS (
    DELETE FROM tasks_statuses WHERE project = sqlc.arg(project)::UUID RETURNING id, name
)
SELECT name::TEXT FROM deleted ORDER BY id;

-- name: RemapProjectTaskStatuses :many
--
-- Moves the project's tasks in a status of @old to the status at the same
-- index in @new (its copy), keeping their place; returns the tasks moved.
--
UPDATE tasks t SET status = m.new_status, updated_at = NOW()
FROM (
    SELECT UNNEST(sqlc.arg(old)::UUID[]) AS old_status, UNNEST(sqlc.arg(new)::UUID[]) AS new_status
) m
WHERE t.project = sqlc.arg(project)::UUID AND t.status = m.old_status
RETURNING t.id;

-- name: CountProjectTasksToReset :one
--
-- How many of the project's tasks would go back to todo when its
-- statuses go: those in a status, neither done nor archived.
--
SELECT COUNT(1) FROM tasks
WHERE project = sqlc.arg(project)::UUID
  AND status IS NOT NULL AND completed_at IS NULL AND archived_at IS NULL;

-- name: ResetProjectTaskStatuses :many
--
-- Sends every task of the project in a status back to todo (done and
-- archived ones keep their state, without a status). Top-level tasks go
-- at the end of the todo column, in the order of their former columns.
-- Returns the tasks changed.
--
WITH todo AS (
    SELECT COALESCE(MAX(position) + 1, 0)::INTEGER AS start FROM tasks
    WHERE project = sqlc.arg(project)::UUID AND parent_task IS NULL AND status IS NULL
), moved AS (
    SELECT id, (ROW_NUMBER() OVER (ORDER BY status, position, id) - 1)::INTEGER AS rank FROM tasks
    WHERE project = sqlc.arg(project)::UUID AND parent_task IS NULL AND status IS NOT NULL
)
UPDATE tasks t SET
    status     = NULL,
    position   = COALESCE((SELECT todo.start FROM todo) + (SELECT moved.rank FROM moved WHERE moved.id = t.id), t.position),
    updated_at = NOW()
WHERE t.project = sqlc.arg(project)::UUID AND t.status IS NOT NULL
RETURNING t.id;


-- ============================================================================
--                                  tasks
-- ============================================================================
--
-- Tasks (and sub-tasks) live in a single table. parent_task IS NULL ->
-- top-level task; parent_task IS NOT NULL -> sub-task (single nesting
-- level enforced in app code).
--

-- name: InsertTask :one
--
-- A new task goes on top of its ordering group (position 0), the caller
-- shifting the group down first with ShiftTaskPositions, or at
-- @position, the end of its group (see CountTaskGroup). @number comes
-- from ClaimTaskNumber in the same transaction.
--
INSERT INTO tasks
(
    project,                -- $1
    parent_task,            -- $2 (nullable)
    name,                   -- $3
    description_document,   -- $4 (nullable)
    assignee,               -- $5 (nullable)
    status,                 -- $6 (nullable)
    due_date,               -- $7 (nullable)
    created_by,             -- $8 (nullable)
    milestone,              -- (nullable)
    sprint,                 -- (nullable)
    workspace,
    number,
    position,
    created_via_app,
    created_via_app_name,
    updated_via_app,
    updated_via_app_name
)
VALUES (
    $1,
    sqlc.narg(parent_task)::UUID,
    $2,
    sqlc.narg(description_document)::UUID,
    sqlc.narg(assignee)::UUID,
    sqlc.narg(status)::UUID,
    sqlc.narg(due_date)::TIMESTAMPTZ,
    sqlc.narg(created_by)::UUID,
    sqlc.narg(milestone)::UUID,
    sqlc.narg(sprint)::INTEGER,
    sqlc.arg(workspace)::UUID,
    sqlc.arg(number)::BIGINT,
    COALESCE(sqlc.narg(position)::INT, 0),
    sqlc.narg(via_app)::UUID,
    sqlc.narg(via_app_name)::TEXT,
    sqlc.narg(via_app)::UUID,
    sqlc.narg(via_app_name)::TEXT
)
RETURNING *;

-- name: LockProjectTasks :exec
--
-- Locks the project row for the rest of the transaction. Every write
-- that moves task positions takes this lock first, so position changes
-- in one project are serialized and groups stay dense (0..n-1). Board
-- creation and slug changes take it too, so slug picks don't race.
--
SELECT id FROM projects WHERE id = $1 FOR UPDATE;

-- name: CountTaskGroup :one
--
-- Counts the tasks of an ordering group, as ShiftTaskPositions defines
-- it: the position after its last task.
--
SELECT COUNT(1)::INT
FROM tasks
WHERE project = sqlc.arg(project)::UUID
  AND (
    (sqlc.narg(parent_task)::UUID IS NULL
      AND parent_task IS NULL
      AND status IS NOT DISTINCT FROM sqlc.narg(status)::UUID)
    OR parent_task = sqlc.narg(parent_task)::UUID
  );

-- name: ShiftTaskPositions :exec
--
-- Adds @delta to the position of every task of an ordering group whose
-- position is >= @from_position: +1 opens a slot, -1 closes a gap.
--
-- The group is either the sub-tasks of @parent_task (when set), or the
-- top-level tasks of the project with status @status (NULL status being
-- the implicit "todo" column). @exclude (optional) leaves one task out,
-- typically the task being moved.
--
UPDATE tasks
SET position = position + sqlc.arg(delta)::INT
WHERE project = sqlc.arg(project)::UUID
  AND position >= sqlc.arg(from_position)::INT
  AND (sqlc.narg(exclude)::UUID IS NULL OR id <> sqlc.narg(exclude)::UUID)
  AND (
    (sqlc.narg(parent_task)::UUID IS NULL
      AND parent_task IS NULL
      AND status IS NOT DISTINCT FROM sqlc.narg(status)::UUID)
    OR parent_task = sqlc.narg(parent_task)::UUID
  );

-- name: SetTaskPlacement :one
--
-- Sets a task's parent, status and position in one statement, for moves.
-- The caller has already made room in the target group. A sub-task has
-- no milestone and no sprint: a task moved under a parent leaves them.
--
UPDATE tasks
SET parent_task = sqlc.narg(parent_task)::UUID,
    milestone  = CASE WHEN sqlc.narg(parent_task)::UUID IS NULL THEN milestone END,
    sprint     = CASE WHEN sqlc.narg(parent_task)::UUID IS NULL THEN sprint END,
    status     = sqlc.narg(status)::UUID,
    position   = sqlc.arg(position)::INT,
    updated_via_app      = sqlc.narg(via_app)::UUID,
    updated_via_app_name = sqlc.narg(via_app_name)::TEXT,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::UUID
RETURNING *;

-- name: SelectTaskByID :one
-- Returns the task with the counts of its direct children, archived ones
-- left out: `sub_tasks_count` all of them, `sub_tasks_done_count` the
-- completed ones; and `comments_count`, its comments not deleted. The
-- correlated subqueries are cheap: tasks are nested at a single level
-- (enforced in app code) so for any sub-task the sub-task counts are
-- always 0, and for top-level rows the `tasks_parent_task_index` partial
-- index covers the lookup; `documents_threads_task_index` covers the
-- comments.
SELECT
    sqlc.embed(t),
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = t.id AND st.archived_at IS NULL) AS sub_tasks_count,
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = t.id AND st.archived_at IS NULL
                                     AND st.completed_at IS NOT NULL) AS sub_tasks_done_count,
    (SELECT COUNT(1) FROM documents_threads th JOIN documents_comments c ON c.thread = th.id
     WHERE th.task = t.id AND c.deleted_at IS NULL) AS comments_count
FROM tasks t
WHERE t.id = $1;

-- name: SelectTaskByDescriptionDocument :one
--
-- Reverse lookup from `tasks.description_document` — used by the
-- documents domain to redirect internal-doc updates into a task
-- update activity entry. Returns the (single) task whose description
-- document equals the supplied id; pgx.ErrNoRows when no task
-- references it (the doc is internal but not a task description).
--
SELECT * FROM tasks WHERE description_document = $1;

-- name: SelectTasksByDescriptionDocuments :many
--
-- The tasks these documents are the descriptions of, by document. Found
-- through the project, which both share for good: description_document has
-- no index.
--
SELECT d.id AS document, t.id AS task
FROM documents d JOIN tasks t ON t.project = d.project AND t.description_document = d.id
WHERE d.id = ANY(sqlc.arg(documents)::UUID[]) AND d.profile = 'task_description';

-- name: SelectTasks :many
--
-- Lists tasks of a project. Optional filters combine with AND; NULL
-- means "no filter". Uses tasks_project_index `(project, id DESC)` to
-- prune by project; ordering by columns other than `id` falls back to
-- a sort node on top — fine at typical per-project task counts.
--
-- The CTE `m` holds the tasks matching the filters; the rows are those of
-- `m`, or, with @nested, the top-level tasks of `m` and the parents of the
-- sub-tasks of `m` (`matches` false for those), the latter only when they
-- pass @archived. Counts, pages and the order are then over those rows.
--
-- Filters:
--   @parent_task: when set, restrict to sub-tasks of this parent. When
--     unset (NULL) AND @top_level_only IS TRUE, restrict to top-level
--     tasks (parent_task IS NULL), unless @nested. Otherwise, no parent
--     filter applies.
--   @nested:   rows are top-level tasks, as above; the sub-tasks of `m`
--     are read with @parents.
--   @parents:  restrict to the sub-tasks of these tasks.
--   @inherit_planning: a sub-task matches @milestone, @sprint,
--     @with_milestone and @with_sprint by its parent's milestone and
--     sprint (it has none of its own). Set with @nested and @parents.
--   @name:     partial match on task name (ILIKE %...%). Case-insensitive.
--   @number:   set alongside @name when the search looks like a task
--             number ("123" / "#123"): that task matches too.
--   @assignee: array of user ids — match tasks assigned to any one of
--             them. Empty / NULL ⇒ no filter.
--   @assigned: tri-state. NULL ⇒ no filter; TRUE ⇒ `assignee IS NOT
--             NULL` (any assigned task); FALSE ⇒ `assignee IS NULL`
--             (unassigned only), or, with @assignee, unassigned or
--             assigned to one of them.
--   @status:   array of status ids — match tasks with any one of the
--             statuses. Empty / NULL ⇒ no filter.
--   @with_status: tri-state. NULL ⇒ no filter; TRUE ⇒ `status IS NOT
--             NULL`; FALSE ⇒ `status IS NULL`, or, with @status, one of
--             them.
--   @with_due: tri-state. NULL ⇒ no filter; TRUE ⇒ `due_date IS NOT
--             NULL` (only tasks with a due date); FALSE ⇒ `due_date IS
--             NULL` (only tasks without a due date).
--   @due_after:  when set, keep tasks whose `due_date >= @due_after`.
--             Tasks with a NULL due_date are dropped (NULL comparison),
--             so the bound implies "has a due date".
--   @due_before: when set, keep tasks whose `due_date <= @due_before`.
--             Same NULL-dropping behaviour as @due_after; the two
--             compose into an inclusive [@due_after, @due_before] range.
--   @archived: when TRUE, also include archived tasks. When FALSE
--             (default; NULL is treated as FALSE), archived tasks are
--             hidden.
--   @completed: when TRUE, also include completed tasks. When FALSE
--             (default; NULL is treated as FALSE), completed tasks are
--             hidden.
--   @milestone: array of milestone ids — match tasks linked to any one of
--             them. Empty / NULL ⇒ no filter.
--   @sprint:   array of sprint numbers — match tasks planned in any one
--             of them. Empty / NULL ⇒ no filter.
--   @with_sprint: tri-state. NULL ⇒ no filter; TRUE ⇒ `sprint IS NOT
--             NULL`; FALSE ⇒ `sprint IS NULL`, or, with @sprint, one of
--             them.
--   @with_milestone: tri-state. NULL ⇒ no filter; TRUE ⇒ `milestone IS
--             NOT NULL`; FALSE ⇒ `milestone IS NULL`, or, with
--             @milestone, one of them.
--   @labels:  a label filter as the labels package encodes it (see
--             labels_match). NULL ⇒ no filter.
--   @completed / @completed_only: a closed task is done, so it counts
--             as completed for both (its completed_at is set).
--   @exclude_closed: when TRUE, closed tasks are hidden, whatever
--             @completed says (boards never show them).
--   @completed_only: when TRUE, keep only completed tasks
--             (`completed_at IS NOT NULL`), whatever @completed says.
--             Composes with every other filter, @archived included:
--             archived tasks stay hidden unless @archived is TRUE.
--   @archived_only: when TRUE, keep only archived tasks (`archived_at
--             IS NOT NULL`), whatever @archived says. Composes with every
--             other filter, @completed included: completed tasks stay
--             hidden unless @completed is TRUE.
--   @with_sub_tasks: tri-state, on the rows (with @nested, the top-level
--             rows only). NULL ⇒ no filter; TRUE ⇒ tasks with sub-tasks;
--             FALSE ⇒ tasks without. Sub-tasks count as sub_tasks_count
--             counts them: those not archived, done ones included.
--
-- Ordering (via @order, defaults to "created" ⇒ id DESC):
--   "created"  — by id (UUIDv7 encodes creation time). Default.
--   "name"     — by LOWER(name) (case-insensitive alphabetical).
--   "assignee" — by assignee uuid. NULLS LAST in both directions so
--                the "unassigned" group always sits at the end of the
--                page regardless of direction.
--   "due_date" — by due_date. NULLS LAST in both directions.
--   "done_at"  — by COALESCE(archived_at, completed_at), i.e. "when
--                did this task leave the active list". NULLS LAST.
--
-- @desc flips the natural direction for the chosen order:
--   created/done_at default DESC (most recent first), @desc=TRUE → ASC.
--   name/assignee/due_date default ASC, @desc=TRUE → DESC.
--
-- A final `id DESC` ensures stable pagination on ties — without it,
-- two tasks with the same name (or same NULL assignee) could shuffle
-- between page boundaries.
--
WITH m AS (
    -- The tasks matching the filters.
    SELECT t.id, t.parent_task
    FROM tasks t
    LEFT JOIN tasks pt ON COALESCE(sqlc.narg('inherit_planning')::BOOL, FALSE) AND pt.id = t.parent_task
    WHERE t.project = $1
      AND CASE WHEN sqlc.narg('parent_task')::UUID IS NOT NULL
        THEN t.parent_task = sqlc.narg('parent_task')::UUID
        WHEN COALESCE(sqlc.narg('nested')::BOOL, FALSE) IS TRUE
        THEN TRUE
        WHEN COALESCE(sqlc.narg('top_level_only')::BOOL, FALSE) IS TRUE
        THEN t.parent_task IS NULL
        ELSE TRUE END
      AND (sqlc.narg('parents')::UUID[] IS NULL OR t.parent_task = ANY(sqlc.narg('parents')::UUID[]))
      AND CASE WHEN sqlc.narg('name')::TEXT IS NOT NULL
        THEN t.name ILIKE ('%' || sqlc.narg('name')::TEXT || '%')
          OR t.number IS NOT DISTINCT FROM sqlc.narg('number')::BIGINT
        ELSE TRUE END
      -- @assigned FALSE with @assignee: either one, checked with @assigned.
      AND (
        COALESCE(cardinality(sqlc.narg('assignee')::UUID[]), 0) = 0
        OR sqlc.narg('assigned')::BOOL = FALSE
        OR t.assignee = ANY(sqlc.narg('assignee')::UUID[])
      )
      AND (
        sqlc.narg('assigned')::BOOL IS NULL
        OR (sqlc.narg('assigned')::BOOL = TRUE AND t.assignee IS NOT NULL)
        OR (sqlc.narg('assigned')::BOOL = FALSE
            AND (t.assignee IS NULL OR t.assignee = ANY(sqlc.narg('assignee')::UUID[])))
      )
      -- @with_status FALSE with @status: either one, checked with @with_status.
      AND (
        COALESCE(cardinality(sqlc.narg('status')::UUID[]), 0) = 0
        OR sqlc.narg('with_status')::BOOL = FALSE
        OR t.status = ANY(sqlc.narg('status')::UUID[])
      )
      AND (
        sqlc.narg('with_status')::BOOL IS NULL
        OR (sqlc.narg('with_status')::BOOL = TRUE AND t.status IS NOT NULL)
        OR (sqlc.narg('with_status')::BOOL = FALSE
            AND (t.status IS NULL OR t.status = ANY(sqlc.narg('status')::UUID[])))
      )
      AND (
        sqlc.narg('with_due')::BOOL IS NULL
        OR (sqlc.narg('with_due')::BOOL = TRUE  AND t.due_date IS NOT NULL)
        OR (sqlc.narg('with_due')::BOOL = FALSE AND t.due_date IS NULL)
      )
      AND (
        sqlc.narg('due_after')::TIMESTAMPTZ IS NULL
        OR t.due_date >= sqlc.narg('due_after')::TIMESTAMPTZ
      )
      AND (
        sqlc.narg('due_before')::TIMESTAMPTZ IS NULL
        OR t.due_date <= sqlc.narg('due_before')::TIMESTAMPTZ
      )
      AND (
        COALESCE(sqlc.narg('archived')::BOOL, FALSE) = TRUE
        OR COALESCE(sqlc.narg('archived_only')::BOOL, FALSE) = TRUE
        OR t.archived_at IS NULL
      )
      AND (
        COALESCE(sqlc.narg('completed')::BOOL, FALSE) = TRUE
        OR COALESCE(sqlc.narg('completed_only')::BOOL, FALSE) = TRUE
        OR t.completed_at IS NULL
      )
      AND (
        COALESCE(sqlc.narg('completed_only')::BOOL, FALSE) = FALSE
        OR t.completed_at IS NOT NULL
      )
      AND (
        COALESCE(sqlc.narg('exclude_closed')::BOOL, FALSE) = FALSE
        OR NOT t.closed
      )
      -- @with_milestone FALSE with @milestone: either one, checked with @with_milestone.
      AND (
        COALESCE(cardinality(sqlc.narg('milestone')::UUID[]), 0) = 0
        OR sqlc.narg('with_milestone')::BOOL = FALSE
        OR COALESCE(t.milestone, pt.milestone) = ANY(sqlc.narg('milestone')::UUID[])
      )
      AND (
        sqlc.narg('with_milestone')::BOOL IS NULL
        OR (sqlc.narg('with_milestone')::BOOL = TRUE AND COALESCE(t.milestone, pt.milestone) IS NOT NULL)
        OR (sqlc.narg('with_milestone')::BOOL = FALSE
            AND (COALESCE(t.milestone, pt.milestone) IS NULL OR COALESCE(t.milestone, pt.milestone) = ANY(sqlc.narg('milestone')::UUID[])))
      )
      -- @with_sprint FALSE with @sprint: either one, checked with @with_sprint.
      AND (
        COALESCE(cardinality(sqlc.narg('sprint')::INTEGER[]), 0) = 0
        OR sqlc.narg('with_sprint')::BOOL = FALSE
        OR COALESCE(t.sprint, pt.sprint) = ANY(sqlc.narg('sprint')::INTEGER[])
      )
      AND (
        sqlc.narg('with_sprint')::BOOL IS NULL
        OR (sqlc.narg('with_sprint')::BOOL = TRUE AND COALESCE(t.sprint, pt.sprint) IS NOT NULL)
        OR (sqlc.narg('with_sprint')::BOOL = FALSE
            AND (COALESCE(t.sprint, pt.sprint) IS NULL OR COALESCE(t.sprint, pt.sprint) = ANY(sqlc.narg('sprint')::INTEGER[])))
      )
      -- @label_values / @label_categories: the filter's prefilter (see the
      -- labels package), checked on the label indexes first; NULL when the
      -- filter cannot narrow.
      AND (
        sqlc.narg('label_values')::UUID[] IS NULL
        OR t.id IN (
          SELECT tl.task FROM tasks_labels tl
          WHERE tl.value = ANY(sqlc.narg('label_values')::UUID[])
             OR tl.category = ANY(sqlc.narg('label_categories')::UUID[])
        )
      )
      AND (
        sqlc.narg('labels')::JSONB IS NULL
        OR labels_match(
          ARRAY(SELECT tl.category FROM tasks_labels tl WHERE tl.task = t.id),
          ARRAY(SELECT tl.value FROM tasks_labels tl WHERE tl.task = t.id),
          sqlc.narg('labels')::JSONB
        )
      )
      AND (
        COALESCE(sqlc.narg('archived_only')::BOOL, FALSE) = FALSE
        OR t.archived_at IS NOT NULL
      )
)
SELECT
    sqlc.embed(t),
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = t.id AND st.archived_at IS NULL) AS sub_tasks_count,
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = t.id AND st.archived_at IS NULL
                                     AND st.completed_at IS NOT NULL) AS sub_tasks_done_count,
    (SELECT COUNT(1) FROM documents_threads th JOIN documents_comments c ON c.thread = th.id
     WHERE th.task = t.id AND c.deleted_at IS NULL) AS comments_count,
    COUNT(1) OVER() AS full_count,
    EXISTS (SELECT 1 FROM m WHERE m.id = t.id) AS matches
FROM tasks t
WHERE t.project = $1
  AND CASE WHEN COALESCE(sqlc.narg('nested')::BOOL, FALSE) IS TRUE
    THEN t.parent_task IS NULL
      AND (t.id IN (SELECT m.id FROM m)
           OR ((COALESCE(sqlc.narg('archived')::BOOL, FALSE) = TRUE
                OR COALESCE(sqlc.narg('archived_only')::BOOL, FALSE) = TRUE
                OR t.archived_at IS NULL)
               AND t.id IN (SELECT m.parent_task FROM m WHERE m.parent_task IS NOT NULL)))
    ELSE t.id IN (SELECT m.id FROM m) END
  AND (
    sqlc.narg('with_sub_tasks')::BOOL IS NULL
    OR EXISTS (SELECT 1 FROM tasks st WHERE st.parent_task = t.id AND st.archived_at IS NULL)
       = sqlc.narg('with_sub_tasks')::BOOL
  )
ORDER BY
  -- name ASC/DESC (case-insensitive)
  CASE WHEN sqlc.narg('order')::TEXT = 'name'
       AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN LOWER(t.name) END ASC,
  CASE WHEN sqlc.narg('order')::TEXT = 'name'
       AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN LOWER(t.name) END DESC,
  -- assignee ASC/DESC, NULLS LAST so unassigned tasks group at the end
  CASE WHEN sqlc.narg('order')::TEXT = 'assignee'
       AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN t.assignee END ASC NULLS LAST,
  CASE WHEN sqlc.narg('order')::TEXT = 'assignee'
       AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN t.assignee END DESC NULLS LAST,
  -- due_date ASC/DESC, NULLS LAST
  CASE WHEN sqlc.narg('order')::TEXT = 'due_date'
       AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN t.due_date END ASC NULLS LAST,
  CASE WHEN sqlc.narg('order')::TEXT = 'due_date'
       AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN t.due_date END DESC NULLS LAST,
  -- done_at = COALESCE(archived_at, completed_at), most recent first
  -- by default; still-active tasks group at the end via NULLS LAST.
  CASE WHEN sqlc.narg('order')::TEXT = 'done_at'
       AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN COALESCE(t.archived_at, t.completed_at) END DESC NULLS LAST,
  CASE WHEN sqlc.narg('order')::TEXT = 'done_at'
       AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN COALESCE(t.archived_at, t.completed_at) END ASC NULLS LAST,
  -- position ASC/DESC: manual order inside an ordering group. Only
  -- meaningful when the other filters select a single group (one status
  -- of top-level tasks, or the sub-tasks of one parent).
  CASE WHEN sqlc.narg('order')::TEXT = 'position'
       AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN t.position END ASC,
  CASE WHEN sqlc.narg('order')::TEXT = 'position'
       AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN t.position END DESC,
  -- default branch: id-ordered (= creation order, since UUIDv7
  -- embeds the millisecond). Triggers when @order is NULL or
  -- explicitly "created".
  CASE WHEN (sqlc.narg('order')::TEXT IS NULL OR sqlc.narg('order')::TEXT = 'created')
       AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN t.id END DESC,
  CASE WHEN (sqlc.narg('order')::TEXT IS NULL OR sqlc.narg('order')::TEXT = 'created')
       AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN t.id END ASC,
  -- Stable tiebreaker for non-id orders so pagination doesn't shuffle.
  t.id DESC
LIMIT $2 OFFSET $3;

-- name: SelectTasksAssigneesForUpdate :many
--
-- Who tasks are assigned to, locked until the change that may assign them
-- to someone else: only those whose assignee changes are announced.
--
SELECT id, assignee FROM tasks WHERE id = ANY(sqlc.arg(ids)::UUID[]) ORDER BY id FOR UPDATE;

-- name: SelectTasksStillAssigned :many
--
-- Among @ids, the open tasks still assigned to a user, for the email
-- telling them: those reassigned, done or archived since are left out.
--
SELECT number, name FROM tasks
WHERE id = ANY(sqlc.arg(ids)::UUID[]) AND assignee = sqlc.arg(user_id)::UUID
  AND completed_at IS NULL AND archived_at IS NULL
ORDER BY number;

-- name: SelectTaskAudienceAmong :many
--
-- Among @users, those a task of @project may notify (a comment on it, its
-- assignment): the active members of the workspace who are members of the
-- project or workspace admins.
--
SELECT uw."user" FROM users_workspaces uw
JOIN projects p ON p.workspace = uw.workspace AND p.id = sqlc.arg(project)::UUID
WHERE uw.active IS TRUE AND uw."user" = ANY(sqlc.arg(users)::UUID[])
  AND (uw.is_admin OR EXISTS (SELECT 1 FROM projects_members up WHERE up.project = p.id AND up."user" = uw."user"));

-- name: UpdateTask :one
--
-- Partial update — every column is COALESCEd against its current value
-- so callers only send what changed: NULL means "no change", a value
-- means "update to this". The nullable columns status / assignee /
-- due_date / milestone / sprint also take a @clear_* flag: TRUE sets the column to NULL and
-- wins over the value (a NULL status is the implicit "todo"). @position
-- is set when a status change moves the task to another column.
--
UPDATE tasks SET
    "name"                 = COALESCE(sqlc.narg(name),                       tasks.name),
    "description_document" = COALESCE(sqlc.narg(description_document)::UUID, tasks.description_document),
    "status"               = CASE WHEN sqlc.arg(clear_status)::BOOLEAN THEN NULL
                                  ELSE COALESCE(sqlc.narg(status), tasks.status) END,
    "assignee"             = CASE WHEN sqlc.arg(clear_assignee)::BOOLEAN THEN NULL
                                  ELSE COALESCE(sqlc.narg(assignee), tasks.assignee) END,
    "due_date"             = CASE WHEN sqlc.arg(clear_due_date)::BOOLEAN THEN NULL
                                  ELSE COALESCE(sqlc.narg(due_date), tasks.due_date) END,
    "milestone"            = CASE WHEN sqlc.arg(clear_milestone)::BOOLEAN THEN NULL
                                  ELSE COALESCE(sqlc.narg(milestone)::UUID, tasks.milestone) END,
    "sprint"               = CASE WHEN sqlc.arg(clear_sprint)::BOOLEAN THEN NULL
                                  ELSE COALESCE(sqlc.narg(sprint)::INTEGER, tasks.sprint) END,
    "position"             = COALESCE(sqlc.narg(position)::INT,               tasks.position),
    updated_via_app      = sqlc.narg(via_app)::UUID,
    updated_via_app_name = sqlc.narg(via_app_name)::TEXT,
    "updated_at"           = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdateTasksBatch :many
--
-- Bulk partial-update for a set of tasks scoped to a project. The
-- `project = $1` filter silently drops ids that don't belong to the
-- project — callers compare len(returned) against the input id list
-- to detect missing or cross-project ids and decide what to do.
--
-- Mutable columns:
--   @assignee     — COALESCE: NULL ⇒ no change, value ⇒ assign;
--                   @clear_assignee = TRUE ⇒ unassign (wins)
--   @due_date     — COALESCE: NULL ⇒ no change, value ⇒ set;
--                   @clear_due_date = TRUE ⇒ remove the due date (wins)
--   @milestone    — COALESCE: NULL ⇒ no change, value ⇒ link;
--                   @clear_milestone = TRUE ⇒ unlink (wins)
--   @sprint       — COALESCE: NULL ⇒ no change, value ⇒ plan in that
--                   sprint; @clear_sprint = TRUE ⇒ unplan (wins)
--   @completed    — tri-state BOOL: NULL ⇒ no change, TRUE ⇒
--                   completed_at = NOW(), FALSE ⇒ completed_at = NULL
--   @archived     — tri-state BOOL: same shape as @completed
--
-- The COALESCE-with-narg and @clear_* idioms mirror `UpdateTask`
-- exactly for the two value columns.
--
-- Returns one row per actually-updated task; callers can re-bind by
-- id when emitting per-task broker / activity events. Emits a single
-- `update` activity per task regardless of which columns changed —
-- consumers wanting to distinguish "completed" vs "general update"
-- can diff `completed_at` before/after, or use the dedicated PUT
-- /tasks/{id}/completed route for one-task transitions.
--
UPDATE tasks SET
    "assignee"     = CASE WHEN sqlc.arg(clear_assignee)::BOOLEAN THEN NULL
                          ELSE COALESCE(sqlc.narg(assignee)::UUID, tasks.assignee) END,
    "due_date"     = CASE WHEN sqlc.arg(clear_due_date)::BOOLEAN THEN NULL
                          ELSE COALESCE(sqlc.narg(due_date)::TIMESTAMPTZ, tasks.due_date) END,
    "milestone"    = CASE WHEN sqlc.arg(clear_milestone)::BOOLEAN THEN NULL
                          ELSE COALESCE(sqlc.narg(milestone)::UUID, tasks.milestone) END,
    "sprint"       = CASE WHEN sqlc.arg(clear_sprint)::BOOLEAN THEN NULL
                          ELSE COALESCE(sqlc.narg(sprint)::INTEGER, tasks.sprint) END,
    "completed_at" = CASE
        WHEN sqlc.narg(completed)::BOOL IS NULL THEN tasks.completed_at
        WHEN sqlc.narg(completed)::BOOL = TRUE  THEN NOW()
        ELSE NULL
    END,
    -- Completing or reopening a closed task leaves it not closed.
    closed         = tasks.closed AND sqlc.narg(completed)::BOOL IS NULL,
    "archived_at"  = CASE
        WHEN sqlc.narg(archived)::BOOL IS NULL THEN tasks.archived_at
        WHEN sqlc.narg(archived)::BOOL = TRUE  THEN NOW()
        ELSE NULL
    END,
    updated_via_app      = sqlc.narg(via_app)::UUID,
    updated_via_app_name = sqlc.narg(via_app_name)::TEXT,
    "updated_at"   = NOW()
WHERE project = $1
  AND id = ANY(sqlc.arg(ids)::UUID[])
RETURNING *;

-- name: SetTaskCompleted :one
--
-- Toggle completion. Pass `completed = TRUE` to mark done (sets
-- completed_at = NOW()); `completed = FALSE` to reopen (clears
-- completed_at). Either way the task is no longer closed: completing a
-- closed task moves it to completed. The action is recorded as a
-- separate activity in the application layer (`complete` action on the
-- activity feed).
--
UPDATE tasks SET
    "completed_at" = CASE WHEN $2::BOOLEAN THEN NOW() ELSE NULL END,
    closed         = FALSE,
    updated_via_app      = sqlc.narg(via_app)::UUID,
    updated_via_app_name = sqlc.narg(via_app_name)::TEXT,
    "updated_at"   = NOW()
WHERE id = $1
RETURNING *;

-- name: SetTaskClosed :one
--
-- Closes a task (`closed = TRUE`): done without being completed, at
-- completed_at = NOW(), a completed task moving to closed. Reopens a
-- closed task (`closed = FALSE`, completed_at cleared); a task that is
-- not closed then keeps its completion.
--
UPDATE tasks SET
    "completed_at" = CASE
        WHEN sqlc.arg(closed)::BOOLEAN THEN NOW()
        WHEN tasks.closed THEN NULL
        ELSE tasks.completed_at
    END,
    closed               = sqlc.arg(closed)::BOOLEAN,
    updated_via_app      = sqlc.narg(via_app)::UUID,
    updated_via_app_name = sqlc.narg(via_app_name)::TEXT,
    "updated_at"         = NOW()
WHERE id = sqlc.arg(id)::UUID
RETURNING *;

-- name: SetTaskUpdatedViaApp :exec
--
-- Marks the last change of a task made outside its row, its description:
-- the app it was made with, or none, and the time of the change.
--
UPDATE tasks SET
    updated_via_app      = sqlc.narg(via_app)::UUID,
    updated_via_app_name = sqlc.narg(via_app_name)::TEXT,
    updated_at           = NOW()
WHERE id = sqlc.arg(id)::UUID;

-- name: SelectTaskFlags :one
--
-- Whether a task is completed (or closed), closed and archived, locked
-- for a toggle: the metrics count only what a toggle changes.
--
SELECT (completed_at IS NOT NULL)::BOOLEAN AS completed, closed, (archived_at IS NOT NULL)::BOOLEAN AS archived
FROM tasks WHERE id = $1 FOR UPDATE;

-- name: SetTaskArchived :one
--
-- Toggle archived state. Same shape as SetTaskCompleted.
--
UPDATE tasks SET
    "archived_at" = CASE WHEN $2::BOOLEAN THEN NOW() ELSE NULL END,
    updated_via_app      = sqlc.narg(via_app)::UUID,
    updated_via_app_name = sqlc.narg(via_app_name)::TEXT,
    "updated_at"  = NOW()
WHERE id = $1
RETURNING *;

-- name: DeleteTask :exec
DELETE FROM tasks WHERE id = $1;

-- name: CountOpenTasksWithStatus :one
--
-- How many tasks in the status are open: neither done nor archived, nor in
-- an archived project. For a group's status, those of every project
-- inheriting it.
--
SELECT COUNT(1) FROM tasks t
JOIN projects p ON p.id = t.project
WHERE t.status = sqlc.arg(status)::UUID
  AND t.completed_at IS NULL AND t.archived_at IS NULL AND p.archived_at IS NULL;

-- name: CountTasksWithStatus :one
--
-- Used by the "delete status" path to surface a count to the UI: "X
-- tasks will lose their status, continue?". The actual orphaning is
-- handled by ON DELETE SET NULL on the FK.
--
SELECT COUNT(1) FROM tasks WHERE status = $1;

-- name: CountSubTasksOfTask :one
--
-- Used by the "delete top-level task" UI to surface "X sub-tasks
-- will be deleted as well, continue?". The actual cascade is handled
-- by tasks_parent_task_fk ON DELETE CASCADE.
--
SELECT COUNT(1) FROM tasks WHERE parent_task = $1;

-- name: CountSubTasks :one
--
-- The counts of a task's direct children, archived ones left out, as
-- SelectTaskByID reads them: for a task returned by a mutation query.
--
SELECT
    COUNT(1) FILTER (WHERE archived_at IS NULL) AS sub_tasks_count,
    COUNT(1) FILTER (WHERE archived_at IS NULL AND completed_at IS NOT NULL) AS sub_tasks_done_count
FROM tasks
WHERE parent_task = $1;

-- name: SelectSubTaskIDs :many
--
-- The ids of a task's direct children, archived ones included: what the
-- tasks_parent_task_fk cascade deletes with it.
--
SELECT id FROM tasks WHERE parent_task = $1 ORDER BY position, id;

-- name: SelectOpenSubTaskIDs :many
--
-- The ids of a task's direct children neither completed nor archived:
-- those completing it with its sub-tasks completes too.
--
SELECT id FROM tasks
WHERE parent_task = $1 AND completed_at IS NULL AND archived_at IS NULL
ORDER BY position, id;

-- name: SelectUnarchivedSubTaskIDs :many
--
-- The ids of a task's direct children not archived, completed ones
-- included: archiving the task archives them with it.
--
SELECT id FROM tasks
WHERE parent_task = $1 AND archived_at IS NULL
ORDER BY position, id;

-- name: SelectSubTaskIDsArchivedWith :many
--
-- The ids of a task's direct children archived with it: in the same
-- transaction, so at the very same `archived_at` (NOW() is the start of
-- the transaction). Unarchiving the task brings them back; a sub-task
-- archived on its own, before, stays archived. Read before the task is
-- unarchived.
--
SELECT st.id FROM tasks st
JOIN tasks p ON p.id = st.parent_task
WHERE st.parent_task = $1 AND st.archived_at = p.archived_at
ORDER BY st.position, st.id;

-- name: ClaimTaskNumber :one
--
-- Hands out the next task number of a workspace: creates its counter on
-- the first task, increments it afterwards. The upsert locks the counter
-- row until the transaction ends, so concurrent creations get distinct
-- numbers; numbers of deleted tasks are not reused.
--
INSERT INTO workspaces_task_counters (workspace, next_number)
VALUES ($1, 2)
ON CONFLICT (workspace) DO UPDATE
    SET next_number = workspaces_task_counters.next_number + 1
RETURNING (next_number - 1)::BIGINT AS number;

-- name: SelectTaskByNumber :one
--
-- A task of the workspace by its number, with the counts of its direct
-- children (same shape as SelectTaskByID).
--
SELECT
    sqlc.embed(t),
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = t.id AND st.archived_at IS NULL) AS sub_tasks_count,
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = t.id AND st.archived_at IS NULL
                                     AND st.completed_at IS NOT NULL) AS sub_tasks_done_count,
    (SELECT COUNT(1) FROM documents_threads th JOIN documents_comments c ON c.thread = th.id
     WHERE th.task = t.id AND c.deleted_at IS NULL) AS comments_count
FROM tasks t
WHERE t.workspace = sqlc.arg(workspace)::UUID AND t.number = sqlc.arg(number)::BIGINT;

-- name: CountSprintTasks :many
--
-- Tasks planned in each of @sprints: all of them, and the done ones
-- (completed or archived). Sprints without tasks have no row.
--
SELECT
    sprint::INTEGER AS sprint,
    COUNT(1) AS tasks_count,
    COUNT(1) FILTER (WHERE completed_at IS NOT NULL OR archived_at IS NOT NULL) AS done_tasks_count
FROM tasks
WHERE project = sqlc.arg(project)::UUID
  AND sprint = ANY(sqlc.arg(sprints)::INTEGER[])
GROUP BY sprint;

-- name: SelectMyTasks :many
--
-- A member's open tasks across the projects of a workspace they are a
-- member of: assigned to them, neither completed nor archived, archived
-- projects and sub-tasks of archived tasks left out (archiving a task
-- archives its sub-tasks; this also covers older data). With the project's name and slug, whether the task
-- is in its project's current sprint, and for a sub-task its parent: its
-- number, name and the counts of its own sub-tasks (as SelectTaskByID).
--
-- Filters:
--   @due_before:     when set, keep tasks due before it (no due date: out).
--   @current_sprint: when TRUE, keep the tasks of their project's current
--                    sprint (sprints on).
--
-- Order: by due date (overdue, then due today, then later: all one
-- ascending order), then the tasks without one, those of their project's
-- current sprint first, by position; id last for stable pages.
--
-- Index: tasks_assignee_open_index (assignee, due_date) for the open
-- tasks of a member.
--
SELECT
    sqlc.embed(t),
    p.name AS project_name,
    p.slug AS project_slug,
    p.milestones_enabled AS project_milestones_enabled,
    p.sprints_enabled AS project_sprints_enabled,
    pt.number AS parent_number,
    pt.name AS parent_name,
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = pt.id AND st.archived_at IS NULL) AS parent_sub_tasks_count,
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = pt.id AND st.archived_at IS NULL
                                     AND st.completed_at IS NOT NULL) AS parent_sub_tasks_done_count,
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = t.id AND st.archived_at IS NULL) AS sub_tasks_count,
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = t.id AND st.archived_at IS NULL
                                     AND st.completed_at IS NOT NULL) AS sub_tasks_done_count,
    (SELECT COUNT(1) FROM documents_threads th JOIN documents_comments c ON c.thread = th.id
     WHERE th.task = t.id AND c.deleted_at IS NULL) AS comments_count,
    COUNT(1) OVER() AS full_count
FROM tasks t
JOIN projects p ON p.id = t.project AND p.workspace = sqlc.arg(workspace)::UUID AND p.archived_at IS NULL
JOIN projects_members up ON up.project = p.id AND up."user" = sqlc.arg(member)::UUID
LEFT JOIN tasks pt ON pt.id = t.parent_task
WHERE t.assignee = sqlc.arg(member)::UUID AND t.completed_at IS NULL AND t.archived_at IS NULL
  AND pt.archived_at IS NULL
  AND (sqlc.narg(due_before)::TIMESTAMPTZ IS NULL OR t.due_date < sqlc.narg(due_before)::TIMESTAMPTZ)
  AND (NOT sqlc.arg(current_sprint)::BOOLEAN OR (p.sprints_enabled AND t.sprint = p.current_sprint))
ORDER BY
    t.due_date ASC NULLS LAST,
    CASE WHEN p.sprints_enabled AND t.sprint = p.current_sprint THEN 0 ELSE 1 END,
    t.position,
    t.id
LIMIT $1 OFFSET $2;

-- name: CountMyDueTasks :one
--
-- How many of a member's open tasks (as SelectMyTasks) are overdue (due
-- before @today, the start of their day) and due today (before
-- @tomorrow).
--
SELECT
    COUNT(1) FILTER (WHERE t.due_date < sqlc.arg(today)::TIMESTAMPTZ) AS overdue,
    COUNT(1) FILTER (WHERE t.due_date >= sqlc.arg(today)::TIMESTAMPTZ
                       AND t.due_date < sqlc.arg(tomorrow)::TIMESTAMPTZ) AS due_today
FROM tasks t
JOIN projects p ON p.id = t.project AND p.workspace = sqlc.arg(workspace)::UUID AND p.archived_at IS NULL
JOIN projects_members up ON up.project = p.id AND up."user" = sqlc.arg(member)::UUID
LEFT JOIN tasks pt ON pt.id = t.parent_task
WHERE t.assignee = sqlc.arg(member)::UUID AND t.completed_at IS NULL AND t.archived_at IS NULL
  AND pt.archived_at IS NULL
  AND t.due_date < sqlc.arg(tomorrow)::TIMESTAMPTZ;

-- name: SearchTasks :many
--
-- The tasks of a workspace's projects the caller sees (public projects,
-- and private ones they are a member of, their own or through their
-- group; all for a workspace admin) whose title and latest description
-- text hold together every word of @query (a prefix tsquery, `ship:* &
-- it:*`), or whose number is @number. The `search_unaccent` configuration
-- ignores case and accents. Completed, closed and archived tasks, and those
-- of archived projects, are found too, after the open ones, unless
-- @open_only.
--
-- With the project's name and slug and a sub-task's parent (as
-- SelectMyTasks), and an excerpt of the description when it holds one of
-- the words (@any_query, `ship:* | it:*`), on one line, matches between
-- U+0002 and U+0003.
--
-- Order: the task numbered @number, then title matches, then open tasks,
-- then the latest updated; id last for stable pages.
--
SELECT
    sqlc.embed(t),
    p.name AS project_name,
    p.slug AS project_slug,
    p.milestones_enabled AS project_milestones_enabled,
    p.sprints_enabled AS project_sprints_enabled,
    pt.number AS parent_number,
    pt.name AS parent_name,
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = pt.id AND st.archived_at IS NULL) AS parent_sub_tasks_count,
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = pt.id AND st.archived_at IS NULL
                                     AND st.completed_at IS NOT NULL) AS parent_sub_tasks_done_count,
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = t.id AND st.archived_at IS NULL) AS sub_tasks_count,
    (SELECT COUNT(1) FROM tasks st WHERE st.parent_task = t.id AND st.archived_at IS NULL
                                     AND st.completed_at IS NOT NULL) AS sub_tasks_done_count,
    (SELECT COUNT(1) FROM documents_threads th JOIN documents_comments c ON c.thread = th.id
     WHERE th.task = t.id AND c.deleted_at IS NULL) AS comments_count,
    (CASE WHEN m.in_description
        THEN REGEXP_REPLACE(
            ts_headline('search_unaccent', d.text, to_tsquery('search_unaccent', sqlc.arg(any_query)::TEXT),
                'StartSel=' || CHR(2) || ', StopSel=' || CHR(3) || ', MaxWords=30, MinWords=10, MaxFragments=1'),
            '\s+', ' ', 'g')
        ELSE '' END)::TEXT AS excerpt,
    COUNT(1) OVER() AS full_count
FROM tasks t
JOIN projects p ON p.id = t.project AND p.workspace = sqlc.arg(workspace)::UUID
LEFT JOIN tasks pt ON pt.id = t.parent_task
LEFT JOIN LATERAL (
    -- The text of the description's latest version, its blocks in order.
    SELECT STRING_AGG(b.text_content, E'\n\n' ORDER BY vb.block_order) AS text
    FROM documents_versions v
    JOIN documents_versions_blocks vb ON vb.document_version = v.id
    JOIN documents_blocks b ON b.id = vb.block_id
    WHERE v.document = t.description_document
      AND v.version = (SELECT MAX(v2.version) FROM documents_versions v2 WHERE v2.document = t.description_document)
) d ON TRUE
CROSS JOIN LATERAL (
    SELECT
        to_tsvector('search_unaccent', t.name) @@ to_tsquery('search_unaccent', sqlc.arg(query)::TEXT) AS in_title,
        (to_tsvector('search_unaccent', t.name) || to_tsvector('search_unaccent', COALESCE(d.text, '')))
            @@ to_tsquery('search_unaccent', sqlc.arg(query)::TEXT) AS in_task,
        to_tsvector('search_unaccent', COALESCE(d.text, ''))
            @@ to_tsquery('search_unaccent', sqlc.arg(any_query)::TEXT) AS in_description,
        (t.completed_at IS NULL AND t.archived_at IS NULL AND p.archived_at IS NULL AND pt.archived_at IS NULL) AS open,
        t.number IS NOT DISTINCT FROM sqlc.narg(number)::BIGINT AS numbered
) m
WHERE (m.in_task OR m.numbered)
  AND (NOT sqlc.arg(open_only)::BOOLEAN OR m.open)
  AND (
    p.private IS FALSE
    OR sqlc.arg(caller_is_ws_admin)::BOOLEAN
    OR EXISTS (SELECT 1 FROM projects_members pm WHERE pm.project = p.id AND pm."user" = sqlc.arg(caller)::UUID)
  )
ORDER BY m.numbered DESC, m.in_title DESC, m.open DESC, t.updated_at DESC, t.id DESC
LIMIT $1 OFFSET $2;
