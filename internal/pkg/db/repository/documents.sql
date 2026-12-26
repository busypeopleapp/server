-- ============================================================================
--                                 documents
-- ============================================================================
--
-- A document belongs to a workspace. Pages live in the folder tree (a home
-- folder, NULL for the root, and links into other folders) and can be
-- linked to projects and tasks; task and milestone descriptions keep their
-- project and stay out of the tree. The content lives in
-- `documents_versions` (snapshot history) and `documents_blocks` (immutable
-- block rows linked to versions via `documents_versions_blocks`).
--
-- Siblings are ordered by `rank`, compared byte by byte (COLLATE "C"):
-- folders, the pages homed in a folder and the pages linked into it share
-- one rank space.
--

-- name: InsertDocument :one
INSERT INTO documents (workspace, folder, "rank", profile, name, project, created_by,
    created_via_app, created_via_app_name, updated_via_app, updated_via_app_name)
VALUES (
    $1,
    sqlc.narg(folder)::UUID,
    $2,
    $3,
    $4,
    sqlc.narg(project)::UUID,
    sqlc.narg(created_by)::UUID,
    sqlc.narg(via_app)::UUID,
    sqlc.narg(via_app_name)::TEXT,
    sqlc.narg(via_app)::UUID,
    sqlc.narg(via_app_name)::TEXT
)
RETURNING *;

-- name: SelectDocumentByID :one
SELECT * FROM documents WHERE id = $1;

-- name: SelectDocumentByIDForUpdate :one
--
-- Same as SelectDocumentByID but takes a row-level lock so concurrent
-- version writers serialize on the parent document. Used by
-- CreateVersion before computing MAX(version) + 1.
--
SELECT * FROM documents WHERE id = $1 FOR UPDATE;

-- name: SelectDocuments :many
--
-- Pages of a workspace, not trashed, the viewer can see, with optional
-- filters:
--   @project: linked to this project.
--   @task:    linked to this task.
--   @todo_task: with a to-do linked to this task, in its current version,
--             at any depth (the page is linked to the task too, which
--             prunes the pages read).
--   @name:    partial, case-insensitive match on the name.
--   @status:  with this status.
--   @labels:  matching this label filter (see labels_match).
--   @reviewer: with this reviewer.
-- Sorted by name.
--
SELECT d.*, COUNT(1) OVER() AS full_count
FROM documents d
WHERE d.workspace = $1
  AND d.profile = 'page'
  AND d.trashed_at IS NULL
  AND (sqlc.narg('project')::UUID IS NULL
       OR EXISTS (SELECT 1 FROM documents_projects dp WHERE dp.document = d.id AND dp.project = sqlc.narg('project')::UUID))
  AND (sqlc.narg('task')::UUID IS NULL
       OR EXISTS (SELECT 1 FROM documents_tasks dt WHERE dt.document = d.id AND dt.task = sqlc.narg('task')::UUID))
  AND (sqlc.narg('todo_task')::UUID IS NULL
       OR (EXISTS (SELECT 1 FROM documents_tasks dt WHERE dt.document = d.id AND dt.task = sqlc.narg('todo_task')::UUID)
           AND EXISTS (
               SELECT 1
               FROM documents_versions v
               JOIN documents_versions_blocks vb ON vb.document_version = v.id
               JOIN documents_blocks b ON b.id = vb.block_id
               WHERE v.document = d.id
                 AND v.version = (SELECT MAX(lv.version) FROM documents_versions lv WHERE lv.document = d.id)
                 AND jsonb_path_exists(
                     b.content,
                     '$.** ? (@.type == "taskItem" && @.attrs.task == $task)',
                     jsonb_build_object('task', sqlc.narg('todo_task')::UUID::TEXT)))))
  AND (sqlc.narg('name')::TEXT IS NULL OR d.name ILIKE ('%' || sqlc.narg('name')::TEXT || '%'))
  AND (sqlc.narg('status')::document_status IS NULL
       OR EXISTS (SELECT 1 FROM documents_properties p WHERE p.document = d.id AND p.status = sqlc.narg('status')::document_status))
  AND (sqlc.narg('label_values')::UUID[] IS NULL
       OR d.id IN (
           SELECT dl.document FROM documents_labels dl
           WHERE dl.value = ANY(sqlc.narg('label_values')::UUID[])
              OR dl.category = ANY(sqlc.narg('label_categories')::UUID[])))
  AND (sqlc.narg('labels')::JSONB IS NULL
       OR labels_match(
         ARRAY(SELECT dl.category FROM documents_labels dl WHERE dl.document = d.id),
         ARRAY(SELECT dl.value FROM documents_labels dl WHERE dl.document = d.id),
         sqlc.narg('labels')::JSONB))
  AND (sqlc.narg('reviewer')::UUID IS NULL
       OR EXISTS (SELECT 1 FROM documents_reviewers r WHERE r.document = d.id AND r."user" = sqlc.narg('reviewer')::UUID))
  -- Unless @all_visible (workspace admins), only the pages the viewer
  -- can see: inheriting from a folder it views, owned, or shared with
  -- one of its principals.
  AND (sqlc.arg('all_visible')::BOOLEAN
       OR (NOT d.restricted AND d.folder = ANY(sqlc.arg('visible_folders')::UUID[]))
       OR EXISTS (SELECT 1 FROM documents_owners o WHERE o.document = d.id AND o."user" = sqlc.arg('viewer')::UUID)
       OR EXISTS (
           SELECT 1 FROM documents_acl a
           WHERE a.document = d.id
             AND (a.principal = 'workspace_members'
                  OR a.principal_user = sqlc.arg('viewer')::UUID
                  OR a.principal_group = ANY(sqlc.arg('viewer_groups')::UUID[])
                  OR (a.principal = 'project_members' AND a.principal_project = ANY(sqlc.arg('viewer_projects')::UUID[]))
                  OR (a.principal = 'project_admins' AND a.principal_project = ANY(sqlc.arg('viewer_admin_projects')::UUID[]))
                  OR a.principal_chat = ANY(sqlc.arg('viewer_chats')::UUID[]))))
ORDER BY LOWER(d.name) ASC, d.id ASC
LIMIT $2 OFFSET $3;

-- name: CountDocumentsLabels :many
--
-- Label counts of the pages of a workspace the viewer can see (not
-- trashed), for facets: per value (`kind` value), the pages having it; per
-- page label category (`kind` unset), the pages without any of its
-- values.
--
WITH visible AS (
    SELECT d.id FROM documents d
    WHERE d.workspace = sqlc.arg(workspace)::UUID
      AND d.profile = 'page'
      AND d.trashed_at IS NULL
  AND (sqlc.arg('all_visible')::BOOLEAN
       OR (NOT d.restricted AND d.folder = ANY(sqlc.arg('visible_folders')::UUID[]))
       OR EXISTS (SELECT 1 FROM documents_owners o WHERE o.document = d.id AND o."user" = sqlc.arg('viewer')::UUID)
       OR EXISTS (
           SELECT 1 FROM documents_acl a
           WHERE a.document = d.id
             AND (a.principal = 'workspace_members'
                  OR a.principal_user = sqlc.arg('viewer')::UUID
                  OR a.principal_group = ANY(sqlc.arg('viewer_groups')::UUID[])
                  OR (a.principal = 'project_members' AND a.principal_project = ANY(sqlc.arg('viewer_projects')::UUID[]))
                  OR (a.principal = 'project_admins' AND a.principal_project = ANY(sqlc.arg('viewer_admin_projects')::UUID[]))
                  OR a.principal_chat = ANY(sqlc.arg('viewer_chats')::UUID[]))))
)
SELECT 'value'::TEXT AS kind, l.value AS id, COUNT(1)::BIGINT AS items
FROM documents_labels l
JOIN visible v ON v.id = l.document
GROUP BY l.value
UNION ALL
SELECT 'unset'::TEXT AS kind, k.id AS id, (
    SELECT COUNT(1) FROM visible v
    WHERE NOT EXISTS (SELECT 1 FROM documents_labels l WHERE l.document = v.id AND l.category = k.id)
)::BIGINT AS items
FROM labels_keys k
WHERE k.workspace = sqlc.arg(workspace)::UUID AND k.project IS NULL;

-- name: UpdateDocument :one
UPDATE documents SET
    "name"       = COALESCE(sqlc.narg(name), documents.name),
    "updated_at" = NOW()
WHERE id = $1
RETURNING *;

-- name: MoveDocument :one
--
-- Moves a page to another home folder (NULL: the root), at a rank.
--
UPDATE documents SET folder = sqlc.narg(folder)::UUID, "rank" = $2, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: SetDocumentTrashed :one
--
-- Moves a page to the trash, or restores it (into @folder: its home, or
-- the root when that folder is gone).
--
UPDATE documents SET
    trashed_at = CASE WHEN sqlc.arg('trashed')::BOOLEAN THEN NOW() ELSE NULL END,
    trashed_by = CASE WHEN sqlc.arg('trashed')::BOOLEAN THEN sqlc.narg('by')::UUID ELSE NULL END,
    folder     = CASE WHEN sqlc.arg('trashed')::BOOLEAN THEN folder ELSE sqlc.narg('folder')::UUID END,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: DeleteDocument :exec
DELETE FROM documents WHERE id = $1;

-- name: CountWorkspaceDocuments :one
--
-- Pages of a workspace (trashed ones included, until purged), as the
-- `documents` quota of its plan counts them. Descriptions and comments are
-- left out.
--
SELECT COUNT(1)::BIGINT FROM documents WHERE workspace = $1 AND profile = 'page';

-- name: SelectSiblings :many
--
-- The children of a folder (NULL: the root), not trashed, in rank order:
-- its folders, the pages homed in it and those linked into it, to place
-- an item among them.
--
SELECT id, kind, r::TEXT AS "rank" FROM (
    SELECT f.id, 'folder'::TEXT AS kind, f."rank" AS r FROM documents_folders f
    WHERE f.workspace = $1 AND f.parent IS NOT DISTINCT FROM sqlc.narg('folder')::UUID AND f.trashed_at IS NULL
    UNION ALL
    SELECT d.id, 'document', d."rank" FROM documents d
    WHERE d.workspace = $1 AND d.profile = 'page' AND d.folder IS NOT DISTINCT FROM sqlc.narg('folder')::UUID
      AND d.trashed_at IS NULL
    UNION ALL
    SELECT l.document, 'link', l."rank" FROM documents_folder_links l
    JOIN documents d ON d.id = l.document
    WHERE sqlc.narg('folder')::UUID IS NOT NULL AND l.folder = sqlc.narg('folder')::UUID AND d.trashed_at IS NULL
) siblings
ORDER BY r COLLATE "C" ASC;

-- name: SelectChildDocuments :many
--
-- The pages of a folder (NULL: the root): those homed in it, and those
-- linked into it (`is_link`), not trashed, in rank order.
--
-- Ranks compare byte by byte (COLLATE "C"); a UNION is sorted by plain
-- columns only, hence the join on the union of ids and positions.
SELECT sqlc.embed(d), c.position::TEXT AS position, c.is_link::BOOLEAN AS is_link
FROM (
    SELECT d.id, d."rank" AS position, FALSE AS is_link
    FROM documents d
    WHERE d.workspace = $1 AND d.profile = 'page' AND d.trashed_at IS NULL
      AND d.folder IS NOT DISTINCT FROM sqlc.narg('folder')::UUID
    UNION ALL
    SELECT l.document, l."rank", TRUE
    FROM documents_folder_links l
    JOIN documents d ON d.id = l.document
    WHERE sqlc.narg('folder')::UUID IS NOT NULL AND l.folder = sqlc.narg('folder')::UUID AND d.trashed_at IS NULL
) c
JOIN documents d ON d.id = c.id
ORDER BY c.position COLLATE "C" ASC, c.is_link ASC, d.id ASC;

-- ============================================================================
--                              documents_folders
-- ============================================================================

-- name: InsertFolder :one
INSERT INTO documents_folders (workspace, parent, name, "rank", restricted, system, project, created_by)
VALUES (
    $1,
    sqlc.narg(parent)::UUID,
    $2,
    $3,
    $4,
    sqlc.narg(system)::documents_folder_system,
    sqlc.narg(project)::UUID,
    sqlc.narg(created_by)::UUID
)
RETURNING *;

-- name: SelectFolder :one
--
-- A folder of a workspace, with the archiving date of its project (a
-- project folder).
--
SELECT sqlc.embed(f), p.archived_at AS project_archived_at
FROM documents_folders f
LEFT JOIN projects p ON p.id = f.project
WHERE f.id = $1 AND f.workspace = $2;

-- name: SelectChildFolders :many
--
-- The folders of a folder (NULL: the root), not trashed, in rank order,
-- with whether they have children and their project's archiving date.
--
SELECT sqlc.embed(f), p.archived_at AS project_archived_at,
    (EXISTS (SELECT 1 FROM documents_folders c WHERE c.parent = f.id AND c.trashed_at IS NULL)
     OR EXISTS (SELECT 1 FROM documents d WHERE d.folder = f.id AND d.trashed_at IS NULL)
     OR EXISTS (SELECT 1 FROM documents_folder_links l JOIN documents d ON d.id = l.document
                WHERE l.folder = f.id AND d.trashed_at IS NULL))::BOOLEAN AS has_children
FROM documents_folders f
LEFT JOIN projects p ON p.id = f.project
WHERE f.workspace = $1 AND f.parent IS NOT DISTINCT FROM sqlc.narg('parent')::UUID AND f.trashed_at IS NULL
ORDER BY f."rank" COLLATE "C" ASC;

-- name: SelectProjectsFolder :one
SELECT * FROM documents_folders WHERE workspace = $1 AND system = 'projects';

-- name: SelectProjectFolder :one
SELECT * FROM documents_folders WHERE project = sqlc.arg(project)::UUID AND system = 'project';

-- name: UpsertIntegrationsFolder :one
--
-- The `/integrations` folder of a workspace, created when missing at the
-- rank given; `created` tells it was.
--
INSERT INTO documents_folders AS f (workspace, name, "rank", restricted, system)
VALUES (sqlc.arg(workspace)::UUID, 'integrations', sqlc.arg(rank)::TEXT, TRUE, 'integrations')
ON CONFLICT (workspace) WHERE system = 'integrations' DO UPDATE SET updated_at = f.updated_at
RETURNING f.id, (f.xmax = 0)::BOOLEAN AS created;

-- name: InsertIntegrationFolder :one
INSERT INTO documents_folders (workspace, parent, name, "rank", restricted, system, integration)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(parent)::UUID,
    sqlc.arg(name)::TEXT,
    sqlc.arg(rank)::TEXT,
    TRUE,
    'integration',
    sqlc.arg(integration)::UUID
)
RETURNING *;

-- name: SelectIntegrationFolder :one
SELECT * FROM documents_folders WHERE integration = sqlc.arg(integration)::UUID AND system = 'integration';

-- name: SelectBotFolder :one
--
-- The folder of the integration a bot is.
--
SELECT f.* FROM documents_folders f
JOIN integrations i ON i.id = f.integration
WHERE i.workspace = sqlc.arg(workspace)::UUID AND i.bot = sqlc.arg(bot)::UUID AND i.removed_at IS NULL;

-- name: RenameFolder :one
UPDATE documents_folders SET name = $3, updated_at = NOW()
WHERE id = $1 AND workspace = $2
RETURNING *;

-- name: UpdateFolderLinkRank :exec
UPDATE documents_folder_links SET "rank" = $3 WHERE document = $1 AND folder = $2;

-- name: MoveFolder :one
UPDATE documents_folders SET parent = sqlc.narg(parent)::UUID, "rank" = $3, updated_at = NOW()
WHERE id = $1 AND workspace = $2
RETURNING *;

-- name: SelectFolderAncestors :many
--
-- A folder and its ancestors, from the folder up to the root's child,
-- with the archiving date of their projects (project folders).
--
WITH RECURSIVE up AS (
    SELECT f.*, 0 AS depth FROM documents_folders f WHERE f.id = $1
    UNION ALL
    SELECT f.*, up.depth + 1 FROM documents_folders f JOIN up ON f.id = up.parent
)
SELECT up.id, up.workspace, up.parent, up.name, up.system, up.project, up.integration, up.restricted, up.trashed_at,
       up.depth, p.archived_at AS project_archived_at
FROM up
LEFT JOIN projects p ON p.id = up.project
ORDER BY up.depth ASC;

-- name: SelectFolderSubtreeHeight :one
--
-- How many levels a folder's subtree has (1: no subfolder), to keep moves
-- within the maximum depth.
--
WITH RECURSIVE down AS (
    SELECT f.id, 1 AS level FROM documents_folders f WHERE f.id = $1
    UNION ALL
    SELECT c.id, down.level + 1 FROM documents_folders c JOIN down ON c.parent = down.id
)
SELECT MAX(level)::INTEGER FROM down;

-- name: SetFolderTreeTrashed :execrows
--
-- Moves a folder, its subfolders and the pages homed in them to the
-- trash, or restores them. Restoring brings back only what was trashed
-- with the folder (at the same time).
--
WITH RECURSIVE tree AS (
    SELECT f.id FROM documents_folders f WHERE f.id = $1
    UNION ALL
    SELECT c.id FROM documents_folders c JOIN tree ON c.parent = tree.id
), folders AS (
    UPDATE documents_folders f SET
        trashed_at = CASE WHEN sqlc.arg('trashed')::BOOLEAN THEN NOW() ELSE NULL END,
        trashed_by = CASE WHEN sqlc.arg('trashed')::BOOLEAN THEN sqlc.narg('by')::UUID ELSE NULL END
    FROM tree
    WHERE f.id = tree.id
      AND (sqlc.arg('trashed')::BOOLEAN OR f.trashed_at = sqlc.narg('trashed_at')::TIMESTAMPTZ)
    RETURNING f.id
)
UPDATE documents d SET
    trashed_at = CASE WHEN sqlc.arg('trashed')::BOOLEAN THEN NOW() ELSE NULL END,
    trashed_by = CASE WHEN sqlc.arg('trashed')::BOOLEAN THEN sqlc.narg('by')::UUID ELSE NULL END
FROM tree
WHERE d.folder = tree.id
  AND (sqlc.arg('trashed')::BOOLEAN AND d.trashed_at IS NULL
       OR NOT sqlc.arg('trashed')::BOOLEAN AND d.trashed_at = sqlc.narg('trashed_at')::TIMESTAMPTZ);

-- name: DeleteFolder :exec
DELETE FROM documents_folders WHERE id = $1;

-- name: TrashProjectFolderDocuments :execrows
--
-- Moves the pages homed in a project's folder (and its subfolders) to the
-- trash, out of the folder that goes away with the project.
--
WITH RECURSIVE tree AS (
    SELECT f.id FROM documents_folders f WHERE f.project = sqlc.arg(project)::UUID AND f.system = 'project'
    UNION ALL
    SELECT c.id FROM documents_folders c JOIN tree ON c.parent = tree.id
)
UPDATE documents d SET trashed_at = COALESCE(d.trashed_at, NOW()), folder = NULL
FROM tree WHERE d.folder = tree.id;

-- ============================================================================
--                       links: folders, projects, tasks
-- ============================================================================

-- name: InsertFolderLink :exec
INSERT INTO documents_folder_links (document, folder, "rank", created_by)
VALUES ($1, $2, $3, sqlc.narg(created_by)::UUID)
ON CONFLICT DO NOTHING;

-- name: DeleteFolderLink :execrows
DELETE FROM documents_folder_links WHERE document = $1 AND folder = $2;

-- name: SelectDocumentFolderLinks :many
SELECT folder FROM documents_folder_links WHERE document = $1 ORDER BY created_at ASC;

-- name: InsertDocumentProject :execrows
INSERT INTO documents_projects (document, project, created_by)
VALUES ($1, $2, sqlc.narg(created_by)::UUID)
ON CONFLICT DO NOTHING;

-- name: DeleteDocumentProject :execrows
DELETE FROM documents_projects WHERE document = $1 AND project = $2;

-- name: SelectDocumentProjects :many
SELECT project FROM documents_projects WHERE document = $1 ORDER BY created_at ASC;

-- name: InsertDocumentTask :execrows
--
-- Links a page to a task by hand; a link from a to-do becomes a manual
-- one, kept when the to-do goes.
--
INSERT INTO documents_tasks (document, task, created_by)
VALUES ($1, $2, sqlc.narg(created_by)::UUID)
ON CONFLICT (document, task) DO UPDATE SET from_todo = FALSE WHERE documents_tasks.from_todo;

-- name: InsertTodoTaskLinks :exec
--
-- Links a page to the tasks of its to-dos; existing links stay as they
-- are.
--
INSERT INTO documents_tasks (document, task, created_by, from_todo)
SELECT sqlc.arg(document)::UUID, t, sqlc.narg(created_by)::UUID, TRUE
FROM UNNEST(sqlc.arg(tasks)::UUID[]) AS t
ON CONFLICT DO NOTHING;

-- name: DeleteStaleTodoTaskLinks :exec
--
-- Drops the links of a page that came from to-dos it no longer has.
--
DELETE FROM documents_tasks
WHERE document = sqlc.arg(document)::UUID AND from_todo AND NOT (task = ANY(sqlc.arg(tasks)::UUID[]));

-- name: DeleteDocumentTask :execrows
DELETE FROM documents_tasks WHERE document = $1 AND task = $2;

-- name: SelectDocumentTasks :many
SELECT task FROM documents_tasks WHERE document = $1 ORDER BY created_at ASC;

-- ============================================================================
--                               documents_owners
-- ============================================================================

-- name: InsertDocumentOwner :exec
INSERT INTO documents_owners (document, "user") VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: DeleteDocumentOwner :execrows
--
-- Removes an owner, unless they are the last one.
--
DELETE FROM documents_owners o
WHERE o.document = $1 AND o."user" = $2
  AND (SELECT COUNT(1) FROM documents_owners WHERE document = $1) > 1;

-- name: SelectDocumentOwners :many
SELECT "user" FROM documents_owners WHERE document = $1 ORDER BY added_on ASC;


-- ============================================================================
--                            documents_versions
-- ============================================================================
--
-- Versions are append-only snapshots. The unique index on
-- (document, version) is the source of truth for sequence integrity;
-- callers either hold SELECT FOR UPDATE on the document row before
-- computing the next version, or retry on unique-violation.
--

-- name: SelectMaxDocumentVersion :one
--
-- Returns the highest version number for a document, or 0 if none
-- exist yet. Combined with SelectDocumentByIDForUpdate in the same
-- transaction this is race-free.
--
SELECT COALESCE(MAX(version), 0)::INTEGER AS max_version
FROM documents_versions
WHERE document = $1;

-- name: InsertDocumentVersion :one
INSERT INTO documents_versions
(
    document,   -- $1
    version,    -- $2
    diff,       -- $3
    via_app,
    via_app_name,
    created_by
)
VALUES (
    $1,
    $2,
    $3,
    sqlc.narg(via_app)::UUID,
    sqlc.narg(via_app_name)::TEXT,
    sqlc.narg(created_by)::UUID
)
RETURNING *;

-- name: SelectDocumentVersionByID :one
SELECT * FROM documents_versions WHERE id = $1;

-- name: SelectDocumentVersionByNumber :one
--
-- Returns the version row identified by (document, version). Used by
-- the diff path that compares a new save against the previous
-- version's blocks.
--
SELECT * FROM documents_versions WHERE document = $1 AND version = $2;

-- name: SelectDocumentVersions :many
--
-- Lists versions of a document, newest-first by default. Pagination
-- via Limit/Offset; the unique (document, version) index covers the
-- access pattern.
--
SELECT v.*, COUNT(1) OVER() AS full_count
FROM documents_versions v
WHERE v.document = $1
ORDER BY v.version DESC
LIMIT $2 OFFSET $3;


-- ============================================================================
--                            documents_blocks
-- ============================================================================
--
-- Blocks are immutable. A block row is written exactly once at the
-- moment its containing version is created. Updates to a document
-- produce new block rows (and new version-to-block link rows), never
-- mutate existing ones.
--

-- name: TouchDocument :exec
--
-- Marks a document updated now: a new version of its content, written
-- with an app or not.
--
UPDATE documents
SET updated_at           = NOW(),
    updated_via_app      = sqlc.narg(via_app)::UUID,
    updated_via_app_name = sqlc.narg(via_app_name)::TEXT
WHERE id = sqlc.arg(id)::UUID;

-- name: SelectTakenBlockIDs :many
--
-- Among @ids, those of existing blocks, of any document.
--
SELECT id FROM documents_blocks WHERE id = ANY(sqlc.arg(ids)::UUID[]);

-- name: InsertDocumentBlock :one
--
-- Inserts a fresh block row. `@id` is optional — when NULL the table
-- default (`uuidv7()`) is used. Callers can supply an id when they
-- need it deterministic (e.g. the document-versioning code that
-- pre-allocates ids to inject into the stored ProseMirror content).
--
INSERT INTO documents_blocks
(
    id,             -- @id (nullable, falls back to uuidv7())
    block_type,     -- $1
    content,        -- $2
    text_content,   -- $3 (nullable)
    created_by,     -- $4 (nullable)
    file,           -- $5 (nullable, image / attachment blocks only)
    via_app,
    via_app_name
)
VALUES (
    COALESCE(sqlc.narg('id')::UUID, uuidv7()),
    $1,
    $2,
    sqlc.narg(text_content)::TEXT,
    sqlc.narg(created_by)::UUID,
    sqlc.narg(file)::UUID,
    sqlc.narg(via_app)::UUID,
    sqlc.narg(via_app_name)::TEXT
)
RETURNING *;

-- name: InsertDocumentBlockFiles :exec
--
-- Records the files a block references, at any depth.
--
INSERT INTO documents_blocks_files (block, file)
SELECT sqlc.arg(block)::UUID, f FROM UNNEST(sqlc.arg(files)::UUID[]) AS f
ON CONFLICT DO NOTHING;

-- name: SelectDocumentBlockByID :one
SELECT * FROM documents_blocks WHERE id = $1;

-- name: DeleteOrphanedDocumentBlocks :execrows
--
-- Drops every `documents_blocks` row that no longer appears in any
-- `documents_versions_blocks` join row. Driven by the per-package
-- cleaner ticker. The `created_at < $1` guard is a safety margin:
-- under PG's default READ COMMITTED, a CreateVersion transaction that
-- has inserted a block but not yet committed the join row is
-- invisible to this query, so in principle the guard is not needed —
-- it remains as belt-and-braces against any future write path that
-- inserts blocks outside a join-row-bearing transaction.
--
DELETE FROM documents_blocks db
WHERE db.created_at < $1
  AND NOT EXISTS (
      SELECT 1 FROM documents_versions_blocks vb WHERE vb.block_id = db.id
  );


-- ============================================================================
--                       documents_versions_blocks
-- ============================================================================
--
-- The link table carrying ordered block→version membership.
--

-- name: InsertDocumentVersionBlock :exec
INSERT INTO documents_versions_blocks
(
    document_version,   -- $1
    block_id,           -- $2
    block_order         -- $3
)
VALUES ($1, $2, $3);

-- name: SelectLatestVersionHasFile :one
--
-- Whether the latest version of a document holds a file, at any depth.
--
SELECT EXISTS (
    SELECT 1
    FROM documents_versions_blocks vb
    JOIN documents_blocks_files f ON f.block = vb.block_id
    WHERE f.file = sqlc.arg(file)::UUID
      AND vb.document_version = (
          SELECT v.id FROM documents_versions v
          WHERE v.document = sqlc.arg(document)::UUID
          ORDER BY v.version DESC
          LIMIT 1
      )
)::BOOLEAN;

-- name: SelectDocumentVersionBlocks :many
--
-- Returns the blocks of a version in display order. Joins through the
-- link table so callers get a single ordered list of block rows.
--
SELECT b.*, vb.block_order
FROM documents_versions_blocks vb
JOIN documents_blocks b ON b.id = vb.block_id
WHERE vb.document_version = $1
ORDER BY vb.block_order ASC, b.id ASC;
