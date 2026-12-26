-- ============================================================================
--                            workspaces_erasures
-- ============================================================================
--
-- A member's data waiting to be erased from a workspace (GDPR erasure). See
-- internal/pkg/erasures/README.md. Every Erase* query is idempotent: a run
-- cut short is run again from the start.
--

-- name: InsertWorkspaceErasure :exec
INSERT INTO workspaces_erasures (workspace, "user", requested_by)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(user_id)::UUID, sqlc.narg(requested_by)::UUID)
ON CONFLICT (workspace, "user") DO NOTHING;

-- name: SelectErasureCheck :one
--
-- Whether a user has a membership in a workspace (active, or closed by an
-- erasure not run yet), whether they are one of its active admins, and how
-- many other active admins and members it has. Locks the workspace row, so
-- two admins erased at the same time cannot leave it without one.
--
WITH locked AS (
    SELECT id FROM workspaces WHERE id = sqlc.arg(workspace)::UUID FOR UPDATE
)
SELECT
    COALESCE(BOOL_OR(uw."user" = sqlc.arg(user_id)::UUID), FALSE)::BOOLEAN AS known,
    COALESCE(BOOL_OR(uw."user" = sqlc.arg(user_id)::UUID AND uw.active AND uw.is_admin), FALSE)::BOOLEAN AS admin,
    (COUNT(1) FILTER (WHERE uw."user" <> sqlc.arg(user_id)::UUID AND uw.active AND uw.is_admin))::BIGINT AS other_admins,
    (COUNT(1) FILTER (WHERE uw."user" <> sqlc.arg(user_id)::UUID AND uw.active))::BIGINT AS other_members
FROM users_workspaces uw
WHERE uw.workspace = (SELECT id FROM locked);

-- name: SelectWorkspaceErasures :many
--
-- The erasures to run, oldest first.
--
SELECT * FROM workspaces_erasures ORDER BY requested_at, workspace, "user" LIMIT $1;

-- name: DeleteWorkspaceErasure :exec
DELETE FROM workspaces_erasures WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID;

-- name: SelectErasureFiles :many
--
-- The files a member uploaded that go with them: those of their messages,
-- call backgrounds and profile pictures, those of the bodies of their
-- comments, and uploads never finished. Their other files, put in shared
-- pages, stay without their uploader (EraseFilesUploader).
--
SELECT f.id FROM files f
WHERE f.workspace = sqlc.arg(workspace)::UUID
  AND f.uploader = sqlc.arg(user_id)::UUID
  AND (
      f.chat IS NOT NULL
      OR f.background
      OR f.profile_picture
      OR f.status = 'pending'
      OR EXISTS (
          SELECT 1
          FROM documents_blocks_files bf
          JOIN documents_versions_blocks vb ON vb.block_id = bf.block
          JOIN documents_versions v ON v.id = vb.document_version
          JOIN documents_comments c ON c.body = v.document
          WHERE bf.file = f.id AND c.author = sqlc.arg(user_id)::UUID
      )
  )
ORDER BY f.id;

-- ----------------------------------------------------------------------------
--                                   Chats
-- ----------------------------------------------------------------------------

-- name: EraseChatEvents :execrows
--
-- The chat log entries that copy their messages, created or edited.
--
DELETE FROM chats_events
WHERE workspace = sqlc.arg(workspace)::UUID
  AND "type" IN ('message.created', 'message.updated')
  AND "data"->>'author' = sqlc.arg(user_id)::UUID::TEXT;

-- name: EraseChatMessagesContents :one
--
-- What hangs on their messages: earlier versions, attached files,
-- reactions, polls (with their votes) and pins.
--
WITH mine AS (
    SELECT m.id FROM chats_messages m
    WHERE m.workspace = sqlc.arg(workspace)::UUID AND m.author = sqlc.arg(user_id)::UUID
), edits AS (
    DELETE FROM chats_messages_edits e USING mine
    WHERE e.workspace = sqlc.arg(workspace)::UUID AND e.message = mine.id
    RETURNING 1
), attached AS (
    DELETE FROM chats_messages_files mf USING mine
    WHERE mf.workspace = sqlc.arg(workspace)::UUID AND mf.message = mine.id
    RETURNING 1
), reactions AS (
    DELETE FROM chats_messages_reactions r USING mine
    WHERE r.workspace = sqlc.arg(workspace)::UUID AND r.message = mine.id
    RETURNING 1
), polls AS (
    DELETE FROM chats_polls p USING mine
    WHERE p.workspace = sqlc.arg(workspace)::UUID AND p.message = mine.id
    RETURNING 1
), pins AS (
    DELETE FROM chats_pins p USING mine
    WHERE p.workspace = sqlc.arg(workspace)::UUID AND p.message = mine.id
    RETURNING 1
)
SELECT ((SELECT COUNT(1) FROM edits) + (SELECT COUNT(1) FROM attached) + (SELECT COUNT(1) FROM reactions)
    + (SELECT COUNT(1) FROM polls) + (SELECT COUNT(1) FROM pins))::BIGINT AS changed;

-- name: EraseChatMessages :execrows
--
-- Their messages become tombstones: content, mentions and author cleared,
-- marked deleted, so threads and replies keep their shape.
--
UPDATE chats_messages SET
    body            = NULL,
    payload         = NULL,
    ciphertext      = NULL,
    epoch           = NULL,
    mls_generation  = NULL,
    mentions        = '{}',
    mention_channel = FALSE,
    mention_here    = FALSE,
    author          = NULL,
    deleted_by      = NULL,
    via_app         = NULL,
    via_app_name    = NULL,
    deleted_at      = COALESCE(deleted_at, NOW())
WHERE workspace = sqlc.arg(workspace)::UUID AND author = sqlc.arg(user_id)::UUID;

-- name: EraseChatMessagesMentions :one
--
-- Their id in other members' messages: mentions (current and earlier
-- versions), deletions and edits.
--
WITH messages AS (
    UPDATE chats_messages SET
        mentions   = ARRAY_REMOVE(mentions, sqlc.arg(user_id)::UUID),
        deleted_by = NULLIF(deleted_by, sqlc.arg(user_id)::UUID)
    WHERE workspace = sqlc.arg(workspace)::UUID
      AND (sqlc.arg(user_id)::UUID = ANY(mentions) OR deleted_by = sqlc.arg(user_id)::UUID)
    RETURNING 1
), edits AS (
    UPDATE chats_messages_edits SET
        mentions  = ARRAY_REMOVE(mentions, sqlc.arg(user_id)::UUID),
        edited_by = NULLIF(edited_by, sqlc.arg(user_id)::UUID)
    WHERE workspace = sqlc.arg(workspace)::UUID
      AND (sqlc.arg(user_id)::UUID = ANY(mentions) OR edited_by = sqlc.arg(user_id)::UUID)
    RETURNING 1
)
SELECT ((SELECT COUNT(1) FROM messages) + (SELECT COUNT(1) FROM edits))::BIGINT AS changed;

-- name: EraseChatParticipation :one
--
-- Their reactions, votes, chat memberships, bans, thread follows, call
-- attendance, call backgrounds, email preferences, and the MLS welcomes
-- of their devices.
--
WITH reactions AS (
    DELETE FROM chats_messages_reactions
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), votes AS (
    DELETE FROM chats_polls_votes
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), members AS (
    DELETE FROM chats_members
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), bans AS (
    DELETE FROM chats_bans
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), follows AS (
    DELETE FROM chats_threads_followers
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), calls AS (
    DELETE FROM chats_calls_participants
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), bots_answers AS (
    DELETE FROM chats_calls_bots_answers
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), backgrounds AS (
    DELETE FROM chats_call_backgrounds
    WHERE workspace = sqlc.arg(workspace)::UUID AND "owner" = sqlc.arg(user_id)::UUID
    RETURNING 1
), prefs AS (
    DELETE FROM chats_email_prefs
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), welcomes AS (
    DELETE FROM chats_mls_welcomes w USING e2ee_devices d
    WHERE w.workspace = sqlc.arg(workspace)::UUID AND d.id = w.device AND d."user" = sqlc.arg(user_id)::UUID
    RETURNING 1
)
SELECT ((SELECT COUNT(1) FROM reactions) + (SELECT COUNT(1) FROM votes) + (SELECT COUNT(1) FROM members)
    + (SELECT COUNT(1) FROM bans) + (SELECT COUNT(1) FROM follows) + (SELECT COUNT(1) FROM calls)
    + (SELECT COUNT(1) FROM bots_answers) + (SELECT COUNT(1) FROM backgrounds) + (SELECT COUNT(1) FROM prefs) + (SELECT COUNT(1) FROM welcomes))::BIGINT AS changed;

-- name: AnonymizeChats :one
--
-- The chats, bans, calls, pins, polls and MLS commits they started or
-- acted on stay, without them; so do the change log entries they were a
-- recipient of.
--
WITH chats_created AS (
    UPDATE chats SET created_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND created_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), bans AS (
    UPDATE chats_bans SET banned_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND banned_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), calls AS (
    UPDATE chats_calls SET
        started_by = NULLIF(started_by, sqlc.arg(user_id)::UUID),
        ended_by   = NULLIF(ended_by, sqlc.arg(user_id)::UUID)
    WHERE workspace = sqlc.arg(workspace)::UUID
      AND (started_by = sqlc.arg(user_id)::UUID OR ended_by = sqlc.arg(user_id)::UUID)
    RETURNING 1
), bots AS (
    UPDATE chats_calls_bots SET invited_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND invited_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), pins AS (
    UPDATE chats_pins SET pinned_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND pinned_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), polls AS (
    UPDATE chats_polls SET closed_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND closed_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), commits AS (
    UPDATE chats_mls_commits SET sender = NULL, sender_device = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND sender = sqlc.arg(user_id)::UUID
    RETURNING 1
), events AS (
    UPDATE chats_events SET recipients = ARRAY_REMOVE(recipients, sqlc.arg(user_id)::UUID)
    WHERE workspace = sqlc.arg(workspace)::UUID AND sqlc.arg(user_id)::UUID = ANY(recipients)
    RETURNING 1
)
SELECT ((SELECT COUNT(1) FROM chats_created) + (SELECT COUNT(1) FROM bans) + (SELECT COUNT(1) FROM calls)
    + (SELECT COUNT(1) FROM bots) + (SELECT COUNT(1) FROM pins) + (SELECT COUNT(1) FROM polls) + (SELECT COUNT(1) FROM commits)
    + (SELECT COUNT(1) FROM events))::BIGINT AS changed;

-- ----------------------------------------------------------------------------
--                                 Documents
-- ----------------------------------------------------------------------------

-- name: ErasePrivatePages :execrows
--
-- The restricted pages only they could open: owned by them alone, shared
-- with no one else. Blocks stay behind for the cleanup ticker.
--
DELETE FROM documents d
WHERE d.workspace = sqlc.arg(workspace)::UUID
  AND d.profile = 'page'
  AND d.restricted
  AND EXISTS (SELECT 1 FROM documents_owners o WHERE o.document = d.id AND o."user" = sqlc.arg(user_id)::UUID)
  AND NOT EXISTS (
      SELECT 1 FROM documents_owners o WHERE o.document = d.id AND o."user" <> sqlc.arg(user_id)::UUID
  )
  AND NOT EXISTS (
      SELECT 1 FROM documents_acl a
      WHERE a.document = d.id
        AND (a.principal <> 'user' OR a.principal_user IS DISTINCT FROM sqlc.arg(user_id)::UUID)
  );

-- name: EraseTaskThreads :execrows
--
-- A task thread left without a comment once theirs go is deleted, as when
-- its last comment is deleted; its comments and their bodies go with it.
--
DELETE FROM documents_threads t
WHERE t.workspace = sqlc.arg(workspace)::UUID
  AND t.task IS NOT NULL
  AND EXISTS (
      SELECT 1 FROM documents_comments c WHERE c.thread = t.id AND c.author = sqlc.arg(user_id)::UUID
  )
  AND NOT EXISTS (
      SELECT 1 FROM documents_comments c
      WHERE c.thread = t.id AND c.deleted_at IS NULL AND c.author IS DISTINCT FROM sqlc.arg(user_id)::UUID
  );

-- name: EraseCommentsBodies :one
--
-- The bodies of their comments: versions (their blocks then go with the
-- cleanup ticker), steps and collaboration state. The body document stays,
-- empty, for the comment's tombstone.
--
WITH bodies AS (
    SELECT c.body FROM documents_comments c
    JOIN documents_threads t ON t.id = c.thread
    WHERE t.workspace = sqlc.arg(workspace)::UUID AND c.author = sqlc.arg(user_id)::UUID
), versions AS (
    DELETE FROM documents_versions v USING bodies WHERE v.document = bodies.body
    RETURNING 1
), steps AS (
    DELETE FROM documents_steps s USING bodies WHERE s.document = bodies.body
    RETURNING 1
), collab AS (
    DELETE FROM documents_collab c USING bodies WHERE c.document = bodies.body
    RETURNING 1
)
SELECT ((SELECT COUNT(1) FROM versions) + (SELECT COUNT(1) FROM steps) + (SELECT COUNT(1) FROM collab))::BIGINT AS changed;

-- name: EraseComments :one
--
-- Their comments become tombstones (author cut, marked deleted), and the
-- reactions to them go, with their own reactions to other comments.
--
WITH reactions AS (
    DELETE FROM documents_comments_reactions r
    USING documents_comments c, documents_threads t
    WHERE r.comment = c.id
      AND t.id = c.thread
      AND t.workspace = sqlc.arg(workspace)::UUID
      AND (r."user" = sqlc.arg(user_id)::UUID OR c.author = sqlc.arg(user_id)::UUID)
    RETURNING 1
), comments AS (
    UPDATE documents_comments c SET author = NULL, deleted_at = COALESCE(c.deleted_at, NOW())
    FROM documents_threads t
    WHERE t.id = c.thread AND t.workspace = sqlc.arg(workspace)::UUID AND c.author = sqlc.arg(user_id)::UUID
    RETURNING 1
)
SELECT ((SELECT COUNT(1) FROM reactions) + (SELECT COUNT(1) FROM comments))::BIGINT AS changed;

-- name: EraseDocumentsPersonal :one
--
-- What was theirs on the pages: ownerships, access grants, favorites,
-- recents, follows, reviewer roles, approvals and reminders.
--
WITH owners AS (
    DELETE FROM documents_owners x USING documents d
    WHERE d.id = x.document AND d.workspace = sqlc.arg(workspace)::UUID AND x."user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), acl AS (
    DELETE FROM documents_acl
    WHERE workspace = sqlc.arg(workspace)::UUID AND principal_user = sqlc.arg(user_id)::UUID
    RETURNING 1
), favorites AS (
    DELETE FROM documents_favorites x USING documents d
    WHERE d.id = x.document AND d.workspace = sqlc.arg(workspace)::UUID AND x."user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), recents AS (
    DELETE FROM documents_recents x USING documents d
    WHERE d.id = x.document AND d.workspace = sqlc.arg(workspace)::UUID AND x."user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), followers AS (
    DELETE FROM documents_followers x USING documents d
    WHERE d.id = x.document AND d.workspace = sqlc.arg(workspace)::UUID AND x."user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), reviewers AS (
    DELETE FROM documents_reviewers x USING documents d
    WHERE d.id = x.document AND d.workspace = sqlc.arg(workspace)::UUID AND x."user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), approvals AS (
    DELETE FROM documents_approvals x USING documents d
    WHERE d.id = x.document AND d.workspace = sqlc.arg(workspace)::UUID AND x."user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), reminders AS (
    DELETE FROM documents_reminders
    WHERE workspace = sqlc.arg(workspace)::UUID
      AND ("user" = sqlc.arg(user_id)::UUID OR created_by = sqlc.arg(user_id)::UUID)
    RETURNING 1
)
SELECT ((SELECT COUNT(1) FROM owners) + (SELECT COUNT(1) FROM acl) + (SELECT COUNT(1) FROM favorites)
    + (SELECT COUNT(1) FROM recents) + (SELECT COUNT(1) FROM followers) + (SELECT COUNT(1) FROM reviewers)
    + (SELECT COUNT(1) FROM approvals) + (SELECT COUNT(1) FROM reminders))::BIGINT AS changed;

-- name: AnonymizeDocuments :one
--
-- The pages, folders, links, steps, properties, threads and pins they
-- made or changed stay, without them.
--
WITH docs AS (
    UPDATE documents SET
        created_by = NULLIF(created_by, sqlc.arg(user_id)::UUID),
        trashed_by = NULLIF(trashed_by, sqlc.arg(user_id)::UUID)
    WHERE workspace = sqlc.arg(workspace)::UUID
      AND (created_by = sqlc.arg(user_id)::UUID OR trashed_by = sqlc.arg(user_id)::UUID)
    RETURNING 1
), folders AS (
    UPDATE documents_folders SET
        created_by = NULLIF(created_by, sqlc.arg(user_id)::UUID),
        trashed_by = NULLIF(trashed_by, sqlc.arg(user_id)::UUID)
    WHERE workspace = sqlc.arg(workspace)::UUID
      AND (created_by = sqlc.arg(user_id)::UUID OR trashed_by = sqlc.arg(user_id)::UUID)
    RETURNING 1
), folder_links AS (
    UPDATE documents_folder_links x SET created_by = NULL
    FROM documents_folders f
    WHERE f.id = x.folder AND f.workspace = sqlc.arg(workspace)::UUID AND x.created_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), projects_links AS (
    UPDATE documents_projects x SET created_by = NULL
    FROM documents d
    WHERE d.id = x.document AND d.workspace = sqlc.arg(workspace)::UUID AND x.created_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), tasks_links AS (
    UPDATE documents_tasks x SET created_by = NULL
    FROM documents d
    WHERE d.id = x.document AND d.workspace = sqlc.arg(workspace)::UUID AND x.created_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), templates AS (
    UPDATE documents_templates x SET created_by = NULL
    FROM documents d
    WHERE d.id = x.document AND d.workspace = sqlc.arg(workspace)::UUID AND x.created_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), steps AS (
    UPDATE documents_steps x SET author = NULL
    FROM documents d
    WHERE d.id = x.document AND d.workspace = sqlc.arg(workspace)::UUID AND x.author = sqlc.arg(user_id)::UUID
    RETURNING 1
), properties AS (
    UPDATE documents_properties x SET updated_by = NULL
    FROM documents d
    WHERE d.id = x.document AND d.workspace = sqlc.arg(workspace)::UUID AND x.updated_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), acl AS (
    UPDATE documents_acl SET created_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND created_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), threads AS (
    UPDATE documents_threads SET
        created_by  = NULLIF(created_by, sqlc.arg(user_id)::UUID),
        resolved_by = NULLIF(resolved_by, sqlc.arg(user_id)::UUID)
    WHERE workspace = sqlc.arg(workspace)::UUID
      AND (created_by = sqlc.arg(user_id)::UUID OR resolved_by = sqlc.arg(user_id)::UUID)
    RETURNING 1
), start_here AS (
    UPDATE documents_start_here SET pinned_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND pinned_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), start_here_teams AS (
    UPDATE documents_start_here_teams SET pinned_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND pinned_by = sqlc.arg(user_id)::UUID
    RETURNING 1
)
SELECT ((SELECT COUNT(1) FROM docs) + (SELECT COUNT(1) FROM folders) + (SELECT COUNT(1) FROM folder_links)
    + (SELECT COUNT(1) FROM projects_links) + (SELECT COUNT(1) FROM tasks_links)
    + (SELECT COUNT(1) FROM templates) + (SELECT COUNT(1) FROM steps) + (SELECT COUNT(1) FROM properties)
    + (SELECT COUNT(1) FROM acl) + (SELECT COUNT(1) FROM threads) + (SELECT COUNT(1) FROM start_here)
    + (SELECT COUNT(1) FROM start_here_teams))::BIGINT AS changed;

-- name: AnonymizeDocumentsBlocks :execrows
--
-- The blocks they wrote in the workspace's pages stay, without them.
--
UPDATE documents_blocks b SET created_by = NULL
WHERE b.created_by = sqlc.arg(user_id)::UUID
  AND EXISTS (
      SELECT 1
      FROM documents_versions_blocks vb
      JOIN documents_versions v ON v.id = vb.document_version
      JOIN documents d ON d.id = v.document
      WHERE vb.block_id = b.id AND d.workspace = sqlc.arg(workspace)::UUID
  );

-- name: AnonymizeDocumentsVersions :execrows
--
-- The versions they saved of the workspace's pages stay, without them.
--
UPDATE documents_versions v SET created_by = NULL
FROM documents d
WHERE v.created_by = sqlc.arg(user_id)::UUID
  AND d.id = v.document
  AND d.workspace = sqlc.arg(workspace)::UUID;

-- ----------------------------------------------------------------------------
--                            Calendars and projects
-- ----------------------------------------------------------------------------

-- name: EraseCalendars :one
--
-- Their personal calendar (its events go with it), their preferences,
-- attendance answers, feeds, CalDAV passwords and sync states; the events
-- they created in shared calendars stay, without them.
--
WITH personal AS (
    DELETE FROM calendars
    WHERE workspace = sqlc.arg(workspace)::UUID AND "owner" = sqlc.arg(user_id)::UUID
    RETURNING 1
), prefs AS (
    DELETE FROM calendars_prefs
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), attendees AS (
    DELETE FROM calendars_attendees
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), feeds AS (
    DELETE FROM calendars_feeds
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), passwords AS (
    DELETE FROM calendars_app_passwords
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), sync_states AS (
    DELETE FROM calendars_sync_states
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), events AS (
    UPDATE calendars_events SET created_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND created_by = sqlc.arg(user_id)::UUID
    RETURNING 1
)
SELECT ((SELECT COUNT(1) FROM personal) + (SELECT COUNT(1) FROM prefs) + (SELECT COUNT(1) FROM attendees)
    + (SELECT COUNT(1) FROM feeds) + (SELECT COUNT(1) FROM passwords) + (SELECT COUNT(1) FROM sync_states)
    + (SELECT COUNT(1) FROM events))::BIGINT AS changed;

-- name: EraseGuestInvitations :one
--
-- The invitations they sent to people outside the workspace stay, for
-- whoever manages the page, without them; their daily count goes.
--
WITH invitations AS (
    UPDATE guests_invitations SET invited_by = NULL, revoked_at = COALESCE(revoked_at, NOW())
    WHERE workspace = sqlc.arg(workspace)::UUID AND invited_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), sent AS (
    DELETE FROM guests_invitations_sent
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
)
SELECT ((SELECT COUNT(1) FROM invitations) + (SELECT COUNT(1) FROM sent))::BIGINT AS changed;

-- name: EraseProjects :one
--
-- Their project and project group memberships, favorite projects and
-- personal boards go;
-- tasks, shared boards and project activity stay, without them (their tasks
-- unassigned).
--
WITH memberships AS (
    DELETE FROM users_projects x USING projects p
    WHERE p.id = x.project AND p.workspace = sqlc.arg(workspace)::UUID AND x."user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), group_memberships AS (
    DELETE FROM projects_groups_members x USING projects_groups g
    WHERE g.id = x."group" AND g.workspace = sqlc.arg(workspace)::UUID AND x."user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), favorites AS (
    DELETE FROM projects_favorites x USING projects p
    WHERE p.id = x.project AND p.workspace = sqlc.arg(workspace)::UUID AND x."user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), personal_boards AS (
    DELETE FROM projects_boards b USING projects p
    WHERE p.id = b.project
      AND p.workspace = sqlc.arg(workspace)::UUID
      AND b."owner" = sqlc.arg(user_id)::UUID
      AND NOT b.shared
    RETURNING 1
), boards AS (
    UPDATE projects_boards b SET
        "owner"   = NULLIF(b."owner", sqlc.arg(user_id)::UUID),
        assignees = ARRAY_REMOVE(b.assignees, sqlc.arg(user_id)::UUID)
    FROM projects p
    WHERE p.id = b.project
      AND p.workspace = sqlc.arg(workspace)::UUID
      AND (b."owner" = sqlc.arg(user_id)::UUID OR sqlc.arg(user_id)::UUID = ANY(b.assignees))
      AND b.shared
    RETURNING 1
), tasks_changed AS (
    UPDATE tasks SET
        assignee   = NULLIF(assignee, sqlc.arg(user_id)::UUID),
        created_by = NULLIF(created_by, sqlc.arg(user_id)::UUID)
    WHERE workspace = sqlc.arg(workspace)::UUID
      AND (assignee = sqlc.arg(user_id)::UUID OR created_by = sqlc.arg(user_id)::UUID)
    RETURNING 1
), activities AS (
    UPDATE projects_activities a SET "user" = NULL
    FROM projects p
    WHERE p.id = a.project AND p.workspace = sqlc.arg(workspace)::UUID AND a."user" = sqlc.arg(user_id)::UUID
    RETURNING 1
)
SELECT ((SELECT COUNT(1) FROM memberships) + (SELECT COUNT(1) FROM group_memberships)
    + (SELECT COUNT(1) FROM favorites) + (SELECT COUNT(1) FROM personal_boards) + (SELECT COUNT(1) FROM boards)
    + (SELECT COUNT(1) FROM tasks_changed) + (SELECT COUNT(1) FROM activities))::BIGINT AS changed;

-- ----------------------------------------------------------------------------
--                         Membership and personal data
-- ----------------------------------------------------------------------------

-- name: EraseFilesUploader :execrows
--
-- The files they put in shared pages stay, without their uploader. Run
-- after their own files were deleted (SelectErasureFiles).
--
UPDATE files SET uploader = NULL
WHERE workspace = sqlc.arg(workspace)::UUID AND uploader = sqlc.arg(user_id)::UUID;

-- name: EraseMembership :one
--
-- Their membership (position, picture), names, onboarding, group
-- memberships, working-hours exemption, notifications (received, and those
-- about what they did), email preferences, sessions, queued mails, OAuth
-- grants and calls, and key-backup chunks of the workspace; the groups,
-- settings and working hours they changed, and the custom emoji they added
-- or deleted, stay, without them.
--
WITH membership AS (
    DELETE FROM users_workspaces
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), names AS (
    DELETE FROM users_names
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), onboarding AS (
    DELETE FROM users_onboarding
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), group_members AS (
    DELETE FROM workspaces_groups_members m USING workspaces_groups g
    WHERE g.id = m."group" AND g.workspace = sqlc.arg(workspace)::UUID AND m."user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), groups_created AS (
    UPDATE workspaces_groups SET created_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND created_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), exempt AS (
    DELETE FROM workspaces_work_hours_exempt
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), work_hours AS (
    UPDATE workspaces_work_hours SET updated_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND updated_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), emoji_created AS (
    UPDATE workspaces_emoji SET created_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND created_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), emoji_deleted AS (
    UPDATE workspaces_emoji SET deleted_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND deleted_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), settings_changed AS (
    UPDATE workspaces_settings SET updated_by = NULL
    WHERE workspace = sqlc.arg(workspace)::UUID AND updated_by = sqlc.arg(user_id)::UUID
    RETURNING 1
), notifications_sent AS (
    DELETE FROM notifications
    WHERE workspace = sqlc.arg(workspace)::UUID
      AND ("user" = sqlc.arg(user_id)::UUID OR actor = sqlc.arg(user_id)::UUID)
    RETURNING 1
), notifications_prefs AS (
    DELETE FROM notifications_email_prefs
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), user_sessions AS (
    DELETE FROM sessions
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), queued_mails AS (
    DELETE FROM mails
    WHERE workspace = sqlc.arg(workspace)::UUID AND recipient = sqlc.arg(user_id)::UUID
    RETURNING 1
), grants AS (
    DELETE FROM oauth_grants
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), calls AS (
    DELETE FROM oauth_calls
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
), backups AS (
    DELETE FROM e2ee_backup_chunks
    WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
    RETURNING 1
)
SELECT ((SELECT COUNT(1) FROM membership) + (SELECT COUNT(1) FROM names) + (SELECT COUNT(1) FROM onboarding)
    + (SELECT COUNT(1) FROM group_members) + (SELECT COUNT(1) FROM groups_created)
    + (SELECT COUNT(1) FROM exempt) + (SELECT COUNT(1) FROM work_hours)
    + (SELECT COUNT(1) FROM emoji_created) + (SELECT COUNT(1) FROM emoji_deleted)
    + (SELECT COUNT(1) FROM settings_changed) + (SELECT COUNT(1) FROM notifications_sent)
    + (SELECT COUNT(1) FROM notifications_prefs) + (SELECT COUNT(1) FROM user_sessions)
    + (SELECT COUNT(1) FROM queued_mails) + (SELECT COUNT(1) FROM grants) + (SELECT COUNT(1) FROM calls)
    + (SELECT COUNT(1) FROM backups))::BIGINT AS changed;
