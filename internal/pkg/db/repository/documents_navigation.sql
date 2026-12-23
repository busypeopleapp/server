-- ============================================================================
--                 documents_favorites, documents_recents, trash
-- ============================================================================

-- name: InsertFavorite :exec
INSERT INTO documents_favorites ("user", document) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: DeleteFavorite :exec
DELETE FROM documents_favorites WHERE "user" = $1 AND document = $2;

-- name: SelectFavoriteDocuments :many
--
-- A member's favorite pages of a workspace, not trashed, newest first.
--
SELECT d.* FROM documents_favorites f JOIN documents d ON d.id = f.document
WHERE f."user" = $1 AND d.workspace = $2 AND d.trashed_at IS NULL
ORDER BY f.created_at DESC, d.id
LIMIT 200;

-- name: UpsertRecent :exec
INSERT INTO documents_recents ("user", document) VALUES ($1, $2)
ON CONFLICT ("user", document) DO UPDATE SET opened_at = NOW();

-- name: TrimRecents :exec
--
-- Keeps a member's 50 latest opened pages.
--
DELETE FROM documents_recents r
WHERE r."user" = $1 AND r.document NOT IN (
    SELECT k.document FROM documents_recents k WHERE k."user" = $1 ORDER BY k.opened_at DESC LIMIT 50);

-- name: SelectRecentDocuments :many
--
-- The pages of a workspace a member opened lately, not trashed, latest
-- first.
--
SELECT d.*, r.opened_at FROM documents_recents r JOIN documents d ON d.id = r.document
WHERE r."user" = $1 AND d.workspace = $2 AND d.trashed_at IS NULL
ORDER BY r.opened_at DESC, d.id
LIMIT 50;

-- name: SelectTrashedDocuments :many
--
-- The trashed pages of a workspace, latest first.
--
SELECT * FROM documents WHERE workspace = $1 AND profile = 'page' AND trashed_at IS NOT NULL
ORDER BY trashed_at DESC, id
LIMIT 500;

-- name: SelectTrashedFolders :many
--
-- The trashed folders of a workspace whose parent is not trashed (those
-- trashed themselves), latest first.
--
SELECT f.* FROM documents_folders f
LEFT JOIN documents_folders p ON p.id = f.parent
WHERE f.workspace = $1 AND f.trashed_at IS NOT NULL AND (p.id IS NULL OR p.trashed_at IS NULL)
ORDER BY f.trashed_at DESC, f.id
LIMIT 500;

-- name: SelectFolderTreePages :many
--
-- The pages homed in a folder and its subfolders.
--
WITH RECURSIVE tree AS (
    SELECT f.id FROM documents_folders f WHERE f.id = $1
    UNION ALL
    SELECT c.id FROM documents_folders c JOIN tree ON c.parent = tree.id
)
SELECT d.id FROM documents d JOIN tree ON d.folder = tree.id WHERE d.profile = 'page';

-- name: SelectExpiredTrash :many
--
-- Pages and top-level trashed folders trashed before a time, oldest first:
-- kind is `page` or `folder`.
--
SELECT x.kind::TEXT AS kind, x.id::UUID AS id, x.workspace::UUID AS workspace, x.trashed_at::TIMESTAMPTZ AS trashed_at
FROM (
    SELECT 'page' AS kind, d.id, d.workspace, d.trashed_at FROM documents d
    WHERE d.profile = 'page' AND d.trashed_at < sqlc.arg(before)::TIMESTAMPTZ
    UNION ALL
    SELECT 'folder' AS kind, f.id, f.workspace, f.trashed_at FROM documents_folders f
    LEFT JOIN documents_folders p ON p.id = f.parent
    WHERE f.trashed_at < sqlc.arg(before)::TIMESTAMPTZ AND (p.id IS NULL OR p.trashed_at IS NULL)
) x
ORDER BY x.trashed_at, x.id
LIMIT $1;

-- name: SearchDocuments :many
--
-- Pages of a workspace, not trashed, the viewer can see, whose name or
-- latest version's text matches a full-text query (`search_unaccent`
-- configuration: case and accents ignored), best first, with an excerpt of
-- the best matching block, as written (matches between U+0002 and U+0003). @labels keeps the pages matching
-- a label filter (see labels_match).
--
SELECT d.*, m.score::REAL AS score, COALESCE(m.excerpt, '')::TEXT AS excerpt, COUNT(1) OVER() AS full_count
FROM documents d
CROSS JOIN LATERAL (
    SELECT
        ts_rank(to_tsvector('search_unaccent', d.name), to_tsquery('search_unaccent', sqlc.arg(query)::TEXT)) * 2
            + COALESCE(MAX(ts_rank(to_tsvector('search_unaccent', COALESCE(b.text_content, '')), to_tsquery('search_unaccent', sqlc.arg(query)::TEXT))), 0) AS score,
        (ARRAY_AGG(
            ts_headline('search_unaccent', b.text_content, to_tsquery('search_unaccent', sqlc.arg(query)::TEXT),
                'StartSel=' || CHR(2) || ', StopSel=' || CHR(3) || ', MaxWords=30, MinWords=10, MaxFragments=1')
            ORDER BY ts_rank(to_tsvector('search_unaccent', COALESCE(b.text_content, '')), to_tsquery('search_unaccent', sqlc.arg(query)::TEXT)) DESC
        ) FILTER (WHERE to_tsvector('search_unaccent', COALESCE(b.text_content, '')) @@ to_tsquery('search_unaccent', sqlc.arg(query)::TEXT)))[1] AS excerpt,
        BOOL_OR(to_tsvector('search_unaccent', COALESCE(b.text_content, '')) @@ to_tsquery('search_unaccent', sqlc.arg(query)::TEXT)) AS in_text
    FROM documents_versions v
    JOIN documents_versions_blocks vb ON vb.document_version = v.id
    JOIN documents_blocks b ON b.id = vb.block_id
    WHERE v.document = d.id
      AND v.version = (SELECT MAX(v2.version) FROM documents_versions v2 WHERE v2.document = d.id)
) m
WHERE d.workspace = $1
  AND d.profile = 'page'
  AND d.trashed_at IS NULL
  AND (to_tsvector('search_unaccent', d.name) @@ to_tsquery('search_unaccent', sqlc.arg(query)::TEXT) OR COALESCE(m.in_text, FALSE))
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
ORDER BY m.score DESC, LOWER(d.name), d.id
LIMIT $2 OFFSET $3;

-- name: InsertTemplate :exec
INSERT INTO documents_templates (document, created_by) VALUES ($1, sqlc.narg(created_by)::UUID) ON CONFLICT DO NOTHING;

-- name: DeleteTemplate :exec
DELETE FROM documents_templates WHERE document = $1;

-- name: IsTemplate :one
SELECT EXISTS (SELECT 1 FROM documents_templates WHERE document = $1)::BOOLEAN AS template;

-- name: SelectTemplateDocuments :many
--
-- The templates of a workspace, not trashed, by name.
--
SELECT d.* FROM documents_templates t JOIN documents d ON d.id = t.document
WHERE d.workspace = $1 AND d.trashed_at IS NULL
ORDER BY LOWER(d.name), d.id
LIMIT 500;

-- name: InsertFollower :exec
INSERT INTO documents_followers (document, "user") VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: DeleteFollower :exec
DELETE FROM documents_followers WHERE document = $1 AND "user" = $2;

-- name: IsFollower :one
SELECT EXISTS (SELECT 1 FROM documents_followers WHERE document = $1 AND "user" = $2)::BOOLEAN AS following;

-- name: SelectFollowers :many
SELECT "user" FROM documents_followers WHERE document = $1 ORDER BY "user";
