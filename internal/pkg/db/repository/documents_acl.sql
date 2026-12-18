-- ============================================================================
--                                documents_acl
-- ============================================================================

-- name: InsertAccessEntry :exec
--
-- Adds an entry on a page or a folder; an existing one of the same
-- principal and source is kept.
--
INSERT INTO documents_acl (
    workspace, document, folder, principal,
    principal_user, principal_group, principal_project, principal_chat,
    level, source, created_by
)
VALUES (
    $1,
    sqlc.narg(document)::UUID,
    sqlc.narg(folder)::UUID,
    $2,
    sqlc.narg(principal_user)::UUID,
    sqlc.narg(principal_group)::UUID,
    sqlc.narg(principal_project)::UUID,
    sqlc.narg(principal_chat)::UUID,
    $3,
    $4,
    sqlc.narg(created_by)::UUID
)
ON CONFLICT DO NOTHING;

-- name: SelectAccessEntries :many
--
-- The entries of a page or a folder, by source then age.
--
SELECT * FROM documents_acl
WHERE document IS NOT DISTINCT FROM sqlc.narg(document)::UUID
  AND folder IS NOT DISTINCT FROM sqlc.narg(folder)::UUID
ORDER BY source ASC, created_at ASC, id ASC;

-- name: SelectDocumentsAccessEntries :many
SELECT * FROM documents_acl WHERE document = ANY(sqlc.arg(documents)::UUID[]);

-- name: SelectWorkspaceFolderAccessEntries :many
--
-- The entries of every folder of a workspace.
--
SELECT * FROM documents_acl WHERE workspace = $1 AND folder IS NOT NULL;

-- name: DeleteDirectAccessEntries :exec
--
-- Drops the entries set by users on a page or a folder, before setting
-- them again.
--
DELETE FROM documents_acl
WHERE source = 'direct'
  AND document IS NOT DISTINCT FROM sqlc.narg(document)::UUID
  AND folder IS NOT DISTINCT FROM sqlc.narg(folder)::UUID;

-- name: DeleteProjectLinkAccessEntries :exec
DELETE FROM documents_acl WHERE document = $1 AND principal_project = $2 AND source = 'project_link';

-- name: SetDocumentRestricted :exec
UPDATE documents SET restricted = $2, updated_at = NOW() WHERE id = $1;

-- name: SetFolderRestricted :exec
UPDATE documents_folders SET restricted = $2, updated_at = NOW() WHERE id = $1;

-- name: SelectWorkspaceFoldersAccess :many
--
-- What deciding the access to every folder of a workspace needs, trashed
-- ones included.
--
SELECT id, parent, restricted, system, project FROM documents_folders WHERE workspace = $1;

-- name: SelectOwnedDocuments :many
--
-- Among @documents, those owned by @owner.
--
SELECT document FROM documents_owners
WHERE "user" = sqlc.arg(owner)::UUID AND document = ANY(sqlc.arg(documents)::UUID[]);

-- ============================================================================
--                         principals of a workspace user
-- ============================================================================

-- name: SelectViewerGroups :many
SELECT gm."group" FROM workspaces_groups_members gm
JOIN workspaces_groups g ON g.id = gm."group"
WHERE g.workspace = $1 AND gm."user" = sqlc.arg(viewer)::UUID;

-- name: SelectViewerProjects :many
SELECT up.project, up.is_admin FROM projects_members up
JOIN projects p ON p.id = up.project
WHERE p.workspace = $1 AND up."user" = sqlc.arg(viewer)::UUID;

-- name: SelectViewerChats :many
SELECT chat FROM chats_members WHERE workspace = $1 AND "user" = sqlc.arg(viewer)::UUID;

-- name: SelectWorkspaceGroupsAmong :many
SELECT id FROM workspaces_groups WHERE workspace = $1 AND id = ANY(sqlc.arg(ids)::UUID[]);

-- name: SelectWorkspaceProjectsAmong :many
SELECT id FROM projects WHERE workspace = $1 AND id = ANY(sqlc.arg(ids)::UUID[]);

-- name: SelectWorkspaceChatsAmong :many
SELECT id FROM chats WHERE workspace = $1 AND id = ANY(sqlc.arg(ids)::UUID[]);

-- name: SelectSharedDocuments :many
--
-- Pages, not trashed, homed in folders the viewer cannot see
-- (@hidden_folders), that the viewer sees all the same: owned, or shared
-- with one of the viewer's principals. By name.
--
SELECT d.*, COUNT(1) OVER() AS full_count
FROM documents d
WHERE d.workspace = $1
  AND d.profile = 'page'
  AND d.trashed_at IS NULL
  AND d.folder = ANY(sqlc.arg('hidden_folders')::UUID[])
  AND (EXISTS (SELECT 1 FROM documents_owners o WHERE o.document = d.id AND o."user" = sqlc.arg('viewer')::UUID)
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
