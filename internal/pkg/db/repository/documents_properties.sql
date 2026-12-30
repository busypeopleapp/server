-- ============================================================================
--                            documents_properties
-- ============================================================================

-- name: SelectDocumentProperties :one
SELECT status, review_date, updated_at, updated_by FROM documents_properties WHERE document = $1;

-- name: UpsertDocumentProperties :one
--
-- Sets a page's status and review date; a new review date is to be
-- notified again.
--
INSERT INTO documents_properties (document, status, review_date, updated_by)
VALUES ($1, $2, $3, $4)
ON CONFLICT (document) DO UPDATE SET
    status          = EXCLUDED.status,
    review_date     = EXCLUDED.review_date,
    review_notified = CASE WHEN documents_properties.review_date IS DISTINCT FROM EXCLUDED.review_date
                           THEN NULL ELSE documents_properties.review_notified END,
    updated_at      = NOW(),
    updated_by      = EXCLUDED.updated_by
RETURNING status, review_date, updated_at, updated_by;

-- name: SelectDocumentReviewers :many
SELECT "user" FROM documents_reviewers WHERE document = $1 ORDER BY "user";

-- name: DeleteDocumentReviewers :exec
DELETE FROM documents_reviewers WHERE document = $1;

-- name: InsertDocumentReviewers :exec
INSERT INTO documents_reviewers (document, "user")
SELECT $1, u FROM UNNEST(sqlc.arg(users)::UUID[]) AS u
ON CONFLICT DO NOTHING;

-- name: SelectDueReviews :many
--
-- The pages, not trashed, whose review date has come and whose reviewers
-- were not told yet, oldest first.
--
SELECT d.id, d.workspace, d.name, p.review_date
FROM documents_properties p
JOIN documents d ON d.id = p.document
WHERE p.review_date <= sqlc.arg(today)::DATE
  AND (p.review_notified IS NULL OR p.review_notified <> p.review_date)
  AND d.trashed_at IS NULL
ORDER BY p.review_date, d.id
LIMIT $1;

-- name: MarkReviewNotified :exec
UPDATE documents_properties SET review_notified = review_date WHERE document = $1;

-- ============================================================================
--                            documents_reminders
-- ============================================================================

-- name: DeleteStaleReminders :many
--
-- Drops the reminders of a page whose dates are gone: those not sent yet,
-- and a to-do's even sent. Returns whose they were.
--
DELETE FROM documents_reminders
WHERE document = $1 AND (sent_at IS NULL OR source = 'todo') AND NOT (mention_key = ANY(sqlc.arg(keys)::TEXT[]))
RETURNING "user";

-- name: InsertReminder :exec
INSERT INTO documents_reminders (workspace, document, "user", mention_key, remind_date, remind_time, zone, block, source,
                                 task)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (document, "user", mention_key) DO NOTHING;

-- name: UpdateReminderBlocks :exec
--
-- Moves the reminders of a page to the blocks now holding their dates, by
-- mention key.
--
UPDATE documents_reminders
SET block = (sqlc.arg(blocks)::UUID[])[ARRAY_POSITION(sqlc.arg(keys)::TEXT[], mention_key)]
WHERE document = $1 AND mention_key = ANY(sqlc.arg(keys)::TEXT[])
  AND block IS DISTINCT FROM (sqlc.arg(blocks)::UUID[])[ARRAY_POSITION(sqlc.arg(keys)::TEXT[], mention_key)];

-- name: SelectReminderKeys :many
--
-- The mention keys a page has reminders for, whoever they are for.
--
SELECT DISTINCT mention_key FROM documents_reminders WHERE document = $1;

-- name: UpdateReminderDone :many
--
-- Sets whether the to-dos of a page's reminders are done, by mention key
-- (@workspace_zone for members without a time zone). One undone once due
-- is settled as sent, not sent late. Returns whose reminders changed.
--
UPDATE documents_reminders
SET done = (sqlc.arg(dones)::BOOLEAN[])[ARRAY_POSITION(sqlc.arg(keys)::TEXT[], mention_key)],
    done_at = CASE WHEN (sqlc.arg(dones)::BOOLEAN[])[ARRAY_POSITION(sqlc.arg(keys)::TEXT[], mention_key)]
                   THEN COALESCE(done_at, NOW()) END,
    sent_at = CASE WHEN NOT (sqlc.arg(dones)::BOOLEAN[])[ARRAY_POSITION(sqlc.arg(keys)::TEXT[], mention_key)]
                        AND sent_at IS NULL AND documents_reminder_due(remind_date, remind_time, zone, (SELECT u.time_zone FROM users u WHERE u.id = "user"), sqlc.arg(workspace_zone)::TEXT) <= NOW()
                   THEN NOW() ELSE sent_at END
WHERE document = $1 AND source = 'todo' AND mention_key = ANY(sqlc.arg(keys)::TEXT[])
  AND done IS DISTINCT FROM (sqlc.arg(dones)::BOOLEAN[])[ARRAY_POSITION(sqlc.arg(keys)::TEXT[], mention_key)]
RETURNING "user";

-- name: SetTaskRemindersDone :many
--
-- Sets whether the to-dos linked to a task are done, as it is completed or
-- reopened (UTC for members without a time zone). One undone once due is
-- settled as sent, not sent late. Returns whose reminders changed, in which
-- workspace.
--
UPDATE documents_reminders
SET done = sqlc.arg(done)::BOOLEAN,
    done_at = CASE WHEN sqlc.arg(done)::BOOLEAN THEN COALESCE(done_at, NOW()) END,
    sent_at = CASE WHEN NOT sqlc.arg(done)::BOOLEAN AND sent_at IS NULL
                        AND documents_reminder_due(remind_date, remind_time, zone,
                            (SELECT u.time_zone FROM users u WHERE u.id = "user"), 'UTC') <= NOW()
                   THEN NOW() ELSE sent_at END
WHERE task = $1 AND source = 'todo' AND done IS DISTINCT FROM sqlc.arg(done)::BOOLEAN
RETURNING workspace, "user";

-- name: SelectDueReminders :many
--
-- The reminders not sent yet, nor turned off, nor done, up to a date (the next day, for
-- zones ahead of UTC), with their member's time zone: of pages not
-- trashed, of comments not deleted whose page is not trashed, of chats, and
-- set alone.
--
SELECT r.id, r.workspace, r.document, r."user", r.remind_date, r.remind_time, r.zone, u.time_zone AS user_zone,
       r.source, r.chat, r.message, r.note, r.created_by, r.description, r.block
FROM documents_reminders r
JOIN users u ON u.id = r."user"
LEFT JOIN documents d ON d.id = r.document
WHERE r.sent_at IS NULL AND r.disabled_at IS NULL AND NOT r.done AND r.remind_date <= sqlc.arg(until)::DATE
  AND (r.document IS NULL OR d.trashed_at IS NULL)
  AND NOT EXISTS (SELECT 1 FROM documents_comments dc
                  JOIN documents_threads dt ON dt.id = dc.thread
                  LEFT JOIN documents cp ON cp.id = dt.document
                  WHERE dc.body = r.document AND (dc.deleted_at IS NOT NULL OR cp.trashed_at IS NOT NULL))
ORDER BY r.remind_date, r.id
LIMIT $1;

-- name: MarkReminderSent :exec
UPDATE documents_reminders SET sent_at = NOW() WHERE id = $1;

-- name: SelectUserReminders :many
--
-- A member's reminders in a workspace, by when they are due (@workspace_zone
-- for members without a time zone): of pages not trashed they can see, of
-- descriptions of projects they can see, of comments not deleted of either
-- (a comment follows its page or its task's project, as DocumentLevels), of
-- chats they read, and those set alone. @state picks the overdue ones (due, not done nor
-- turned off, sent or not; oldest first), the upcoming ones (not due yet,
-- not done nor turned off; soonest first), the done ones (latest done
-- first), the sent ones, the turned off ones, or all (empty).
--
SELECT r.*, d.name AS document_name, c.name AS chat_name, u.time_zone AS user_zone,
       documents_reminder_due(r.remind_date, r.remind_time, r.zone, u.time_zone, sqlc.arg(workspace_zone)::TEXT)::TIMESTAMPTZ AS due_at,
       COUNT(1) OVER() AS full_count
FROM documents_reminders r
JOIN users u ON u.id = r."user"
LEFT JOIN documents d ON d.id = r.document
LEFT JOIN chats c ON c.id = r.chat
LEFT JOIN documents_comments dc ON dc.body = d.id
LEFT JOIN documents_threads dt ON dt.id = dc.thread
LEFT JOIN tasks ct ON ct.id = dt.task
LEFT JOIN documents pg ON pg.id = COALESCE(dt.document, d.id) AND pg.profile = 'page'
LEFT JOIN projects p ON p.id = COALESCE(ct.project, d.project)
WHERE r.workspace = $1 AND r."user" = sqlc.arg('viewer')::UUID
  AND (sqlc.arg(state)::TEXT = ''
       OR (sqlc.arg(state)::TEXT = 'upcoming' AND NOT r.done AND r.disabled_at IS NULL
           AND documents_reminder_due(r.remind_date, r.remind_time, r.zone, u.time_zone, sqlc.arg(workspace_zone)::TEXT) > NOW())
       OR (sqlc.arg(state)::TEXT = 'done' AND r.done)
       OR (sqlc.arg(state)::TEXT = 'sent' AND r.sent_at IS NOT NULL)
       OR (sqlc.arg(state)::TEXT = 'disabled' AND r.disabled_at IS NOT NULL AND r.sent_at IS NULL)
       OR (sqlc.arg(state)::TEXT = 'overdue' AND NOT r.done AND r.disabled_at IS NULL
           AND documents_reminder_due(r.remind_date, r.remind_time, r.zone, u.time_zone, sqlc.arg(workspace_zone)::TEXT) <= NOW()))
  AND (r.chat IS NULL
       OR EXISTS (SELECT 1 FROM chats_members cm WHERE cm.chat = r.chat AND cm."user" = r."user")
       OR (c.kind = 'channel' AND c.visibility = 'public'
           AND NOT EXISTS (SELECT 1 FROM chats_bans cb WHERE cb.chat = r.chat AND cb."user" = r."user")))
  AND (r.document IS NULL OR (d.trashed_at IS NULL AND pg.trashed_at IS NULL AND dc.deleted_at IS NULL
       AND (sqlc.arg('all_visible')::BOOLEAN
       OR (NOT pg.restricted AND pg.folder = ANY(sqlc.arg('visible_folders')::UUID[]))
       OR EXISTS (SELECT 1 FROM documents_owners o WHERE o.document = pg.id AND o."user" = sqlc.arg('viewer')::UUID)
       OR EXISTS (
           SELECT 1 FROM documents_acl a
           WHERE a.document = pg.id
             AND (a.principal = 'workspace_members'
                  OR a.principal_user = sqlc.arg('viewer')::UUID
                  OR a.principal_group = ANY(sqlc.arg('viewer_groups')::UUID[])
                  OR (a.principal = 'project_members' AND a.principal_project = ANY(sqlc.arg('viewer_projects')::UUID[]))
                  OR (a.principal = 'project_admins' AND a.principal_project = ANY(sqlc.arg('viewer_admin_projects')::UUID[]))
                  OR a.principal_chat = ANY(sqlc.arg('viewer_chats')::UUID[])))
       OR NOT p.private
       OR p.id = ANY(sqlc.arg('viewer_projects')::UUID[]))))
ORDER BY CASE WHEN sqlc.arg(state)::TEXT = 'done' THEN r.done_at END DESC NULLS LAST, documents_reminder_due(r.remind_date, r.remind_time, r.zone, u.time_zone, sqlc.arg(workspace_zone)::TEXT), r.id
LIMIT $2 OFFSET $3;

-- name: SetReminderDisabled :execrows
--
-- Turns a member's reminder off (or back on), unless already sent; no row
-- for another member's, or a sent one.
--
UPDATE documents_reminders
SET disabled_at = CASE WHEN sqlc.arg(disabled)::BOOLEAN THEN COALESCE(disabled_at, NOW()) END
WHERE id = $1 AND workspace = $2 AND "user" = $3 AND sent_at IS NULL;

-- name: SetReminderDone :execrows
--
-- Marks a member's reminder done, or not, but a to-do's (done as its
-- to-do is). Done, it is not sent; undone once due (@due), it is settled as
-- sent, not sent late. No row for another member's, or a to-do's.
--
UPDATE documents_reminders
SET done = sqlc.arg(done)::BOOLEAN,
    done_at = CASE WHEN sqlc.arg(done)::BOOLEAN THEN COALESCE(done_at, NOW()) END,
    sent_at = CASE WHEN NOT sqlc.arg(done)::BOOLEAN AND sent_at IS NULL AND sqlc.arg(due)::BOOLEAN
                   THEN NOW() ELSE sent_at END
WHERE id = $1 AND workspace = $2 AND "user" = $3 AND source <> 'todo';

-- name: SelectUserReminder :one
--
-- A member's reminder in a workspace, with its page's name and the
-- member's time zone; none of a trashed page, or of a comment deleted or of
-- a trashed page.
--
SELECT r.*, d.name AS document_name, c.name AS chat_name, u.time_zone AS user_zone,
       documents_reminder_due(r.remind_date, r.remind_time, r.zone, u.time_zone, sqlc.arg(workspace_zone)::TEXT)::TIMESTAMPTZ AS due_at
FROM documents_reminders r
JOIN users u ON u.id = r."user"
LEFT JOIN documents d ON d.id = r.document
LEFT JOIN chats c ON c.id = r.chat
WHERE r.id = $1 AND r.workspace = $2 AND r."user" = $3
  AND (r.document IS NULL OR d.trashed_at IS NULL)
  AND NOT EXISTS (SELECT 1 FROM documents_comments dc
                  JOIN documents_threads dt ON dt.id = dc.thread
                  LEFT JOIN documents cp ON cp.id = dt.document
                  WHERE dc.body = r.document AND (dc.deleted_at IS NOT NULL OR cp.trashed_at IS NOT NULL));

-- name: SelectReachableReminder :one
--
-- A reminder in a workspace, of a member or set by them for another
-- (@viewer), as SelectUserReminder; none of a trashed page, or of a comment
-- deleted or of a trashed page.
--
SELECT r.*, d.name AS document_name, c.name AS chat_name, u.time_zone AS user_zone,
       documents_reminder_due(r.remind_date, r.remind_time, r.zone, u.time_zone, sqlc.arg(workspace_zone)::TEXT)::TIMESTAMPTZ AS due_at
FROM documents_reminders r
JOIN users u ON u.id = r."user"
LEFT JOIN documents d ON d.id = r.document
LEFT JOIN chats c ON c.id = r.chat
WHERE r.id = $1 AND r.workspace = $2
  AND (r."user" = sqlc.arg(viewer)::UUID OR r.created_by = sqlc.arg(viewer)::UUID)
  AND (r.document IS NULL OR d.trashed_at IS NULL)
  AND NOT EXISTS (SELECT 1 FROM documents_comments dc
                  JOIN documents_threads dt ON dt.id = dc.thread
                  LEFT JOIN documents cp ON cp.id = dt.document
                  WHERE dc.body = r.document AND (dc.deleted_at IS NOT NULL OR cp.trashed_at IS NOT NULL));

-- name: SelectReminderChatPrivate :one
--
-- Whether a chat is private: its reminders hold no text.
--
SELECT (visibility = 'private')::BOOLEAN AS private FROM chats WHERE id = $1;

-- name: UpdateSetReminder :execrows
--
-- Changes a reminder a member set for themselves, not sent yet. A null
-- argument keeps the value; an empty text clears it. No row for another's,
-- or a sent one.
--
UPDATE documents_reminders
SET note = CASE WHEN sqlc.narg(note)::TEXT IS NULL THEN note ELSE NULLIF(sqlc.narg(note)::TEXT, '') END,
    description = CASE WHEN sqlc.narg(description)::TEXT IS NULL THEN description
                       ELSE NULLIF(sqlc.narg(description)::TEXT, '') END,
    remind_date = COALESCE(sqlc.narg(remind_date)::DATE, remind_date),
    remind_time = CASE WHEN sqlc.arg(set_time)::BOOLEAN THEN sqlc.narg(remind_time)::TIME ELSE remind_time END,
    zone = CASE WHEN sqlc.narg(zone)::TEXT IS NULL THEN zone ELSE NULLIF(sqlc.narg(zone)::TEXT, '') END
WHERE id = $1 AND workspace = $2 AND "user" = $3 AND created_by = $3 AND source IN ('chat', 'note')
  AND sent_at IS NULL;

-- name: InsertSetReminder :one
--
-- A member's reminder set by them or by another member: from a chat
-- (source chat: /remindme, /remind @paul), maybe about one of its
-- messages, maybe with a note; or alone (source note: no chat, a note). A
-- note may have a description.
--
INSERT INTO documents_reminders (workspace, "user", mention_key, remind_date, remind_time, zone, source, chat,
                                 message, note, created_by, description)
VALUES ($1, $2, '', $3, $4, $5, sqlc.arg(source)::document_reminder_source, $6, $7, $8, $9, $10)
RETURNING id;

-- name: CountRemindersSetForOthers :one
--
-- How many reminders a member set for others, not sent yet, in a
-- workspace.
--
SELECT COUNT(*) FROM documents_reminders
WHERE workspace = $1 AND created_by = $2 AND "user" <> $2 AND sent_at IS NULL;

-- name: SelectRemindersSetForOthers :many
--
-- The reminders a member set for others in a workspace, by when they are
-- due (@workspace_zone for members without a time zone).
--
SELECT r.*, d.name AS document_name, c.name AS chat_name, u.time_zone AS user_zone,
       documents_reminder_due(r.remind_date, r.remind_time, r.zone, u.time_zone, sqlc.arg(workspace_zone)::TEXT)::TIMESTAMPTZ AS due_at,
       COUNT(1) OVER() AS full_count
FROM documents_reminders r
JOIN users u ON u.id = r."user"
LEFT JOIN documents d ON d.id = r.document
LEFT JOIN chats c ON c.id = r.chat
WHERE r.workspace = $1 AND r.created_by = sqlc.arg(creator)::UUID AND r."user" <> sqlc.arg(creator)::UUID
ORDER BY documents_reminder_due(r.remind_date, r.remind_time, r.zone, u.time_zone, sqlc.arg(workspace_zone)::TEXT), r.id
LIMIT $2 OFFSET $3;

-- name: DeleteReminderSetForOther :many
--
-- Cancels a reminder a member set for another, not sent yet. Returns whose
-- it was; no row otherwise.
--
DELETE FROM documents_reminders
WHERE id = $1 AND workspace = $2 AND created_by = sqlc.arg(creator)::UUID AND "user" <> sqlc.arg(creator)::UUID
  AND sent_at IS NULL
RETURNING "user";

-- name: CountUpcomingSetReminders :one
--
-- How many reminders set from chats or alone a member has, not sent yet,
-- in a workspace.
--
SELECT COUNT(*) FROM documents_reminders
WHERE workspace = $1 AND "user" = $2 AND source IN ('chat', 'note') AND sent_at IS NULL;

-- name: SelectReminderChatReadable :one
--
-- Whether a member still reads a chat: a member of it, or of the workspace
-- for a public channel they are not banned from.
--
SELECT EXISTS (
    SELECT 1 FROM chats c
    WHERE c.id = sqlc.arg(chat)::UUID
      AND (EXISTS (SELECT 1 FROM chats_members cm WHERE cm.chat = c.id AND cm."user" = sqlc.arg(member)::UUID)
           OR (c.kind = 'channel' AND c.visibility = 'public'
               AND NOT EXISTS (SELECT 1 FROM chats_bans cb WHERE cb.chat = c.id AND cb."user" = sqlc.arg(member)::UUID)))
)::BOOLEAN;

-- name: CountVisibleReviews :one
--
-- Pages of a workspace, not trashed, the viewer can see (as
-- SelectDocuments): those they review whose review date (a date) is on or
-- before @today, and those in review.
--
SELECT
    COUNT(1) FILTER (WHERE p.review_date <= sqlc.arg(today)::DATE
                       AND EXISTS (SELECT 1 FROM documents_reviewers r
                                   WHERE r.document = d.id AND r."user" = sqlc.arg('viewer')::UUID)) AS reviews_due,
    COUNT(1) FILTER (WHERE p.status = 'in_review') AS in_review
FROM documents d
JOIN documents_properties p ON p.document = d.id
WHERE d.workspace = sqlc.arg(workspace)::UUID
  AND d.profile = 'page'
  AND d.trashed_at IS NULL
  AND (p.review_date <= sqlc.arg(today)::DATE OR p.status = 'in_review')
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
                  OR a.principal_chat = ANY(sqlc.arg('viewer_chats')::UUID[]))));
