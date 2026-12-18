--
-- Onboarding (internal/pkg/onboarding): a member's "Get set up" checklist
-- in a workspace. What they skipped, dismissed and completed is stored
-- (users_onboarding, no row for a fresh checklist); whether each step is
-- done is read live.
--

-- name: SelectOnboarding :one
--
-- A member's checklist in a workspace, and what is done, in one query:
--   profile:      their effective names (workspace-specific, else
--                 instance-level) have a first and last name, or a
--                 nickname when the workspace uses them (@use_nicknames).
--   time_zone:    their profile has a time zone.
--   encryption:   they have an identity and an active device (when: the
--                 first active device).
--   projects:     they are a member of a project of the workspace (when:
--                 the first they joined); has_projects tells the workspace
--                 has any.
--   calendar_app: they have an app password or an .ics feed in the
--                 workspace (when: the first).
--   hello:        they wrote in a channel of the workspace that is not
--                 private (chats_messages_author_index).
--   reported:     the steps the client reports done ({step: done_at}).
-- The times are the epoch (1970-01-01) when not done.
--
SELECT
    COALESCE(o.skipped, '{}'::JSONB)::JSONB AS skipped,
    COALESCE(o.reported, '{}'::JSONB)::JSONB AS reported,
    o.dismissed_at,
    o.completed_at,
    (
        (NULLIF(TRIM(COALESCE(w.first_name, i.first_name)), '') IS NOT NULL
         AND NULLIF(TRIM(COALESCE(w.last_name, i.last_name)), '') IS NOT NULL)
        OR (sqlc.arg(use_nicknames)::BOOLEAN AND NULLIF(TRIM(COALESCE(w.nickname, i.nickname)), '') IS NOT NULL)
    )::BOOLEAN AS profile,
    EXISTS (SELECT 1 FROM users u WHERE u.id = sqlc.arg(user_id)::UUID AND u.time_zone IS NOT NULL)::BOOLEAN
        AS time_zone,
    COALESCE((SELECT MIN(d.created_at) FROM e2ee_identities ei
     JOIN e2ee_devices d ON d."user" = ei."user" AND d.revoked_at IS NULL
     WHERE ei."user" = sqlc.arg(user_id)::UUID), 'epoch')::TIMESTAMPTZ AS encryption_at,
    EXISTS (SELECT 1 FROM projects p WHERE p.workspace = sqlc.arg(workspace)::UUID)::BOOLEAN AS has_projects,
    COALESCE((SELECT MIN(up.added_on) FROM projects_members up
     JOIN projects p ON p.id = up.project AND p.workspace = sqlc.arg(workspace)::UUID
     WHERE up."user" = sqlc.arg(user_id)::UUID), 'epoch')::TIMESTAMPTZ AS projects_at,
    COALESCE((SELECT MIN(s.at) FROM (
        SELECT ap.created_at AS at FROM calendars_app_passwords ap
        WHERE ap.workspace = sqlc.arg(workspace)::UUID AND ap."user" = sqlc.arg(user_id)::UUID
        UNION ALL
        SELECT f.created_at FROM calendars_feeds f
        WHERE f.workspace = sqlc.arg(workspace)::UUID AND f."user" = sqlc.arg(user_id)::UUID
    ) s), 'epoch')::TIMESTAMPTZ AS calendar_app_at,
    EXISTS (
        SELECT 1 FROM chats_messages m
        JOIN chats c ON c.workspace = m.workspace AND c.id = m.chat
        WHERE m.workspace = sqlc.arg(workspace)::UUID AND m.author = sqlc.arg(user_id)::UUID
          AND m.kind <> 'system' AND m.deleted_at IS NULL
          AND c.kind = 'channel' AND c.visibility <> 'private'
    )::BOOLEAN AS hello
FROM (SELECT 1) AS one
LEFT JOIN users_onboarding o ON o."user" = sqlc.arg(user_id)::UUID AND o.workspace = sqlc.arg(workspace)::UUID
LEFT JOIN users_names w ON w."user" = sqlc.arg(user_id)::UUID AND w.workspace = sqlc.arg(workspace)::UUID
LEFT JOIN users_names i ON i."user" = sqlc.arg(user_id)::UUID AND i.workspace IS NULL;

-- name: SkipOnboardingStep :exec
--
-- Marks a step skipped, keeping when it first was.
--
INSERT INTO users_onboarding ("user", workspace, skipped)
VALUES (sqlc.arg(user_id)::UUID, sqlc.arg(workspace)::UUID, jsonb_build_object(sqlc.arg(step)::TEXT, NOW()))
ON CONFLICT ("user", workspace) DO UPDATE
SET skipped = CASE WHEN users_onboarding.skipped ? sqlc.arg(step)::TEXT THEN users_onboarding.skipped
                   ELSE users_onboarding.skipped || jsonb_build_object(sqlc.arg(step)::TEXT, NOW()) END;

-- name: ReportOnboardingStep :exec
--
-- Records a step the client reports done, keeping when it first was.
--
INSERT INTO users_onboarding ("user", workspace, reported)
VALUES (sqlc.arg(user_id)::UUID, sqlc.arg(workspace)::UUID, jsonb_build_object(sqlc.arg(step)::TEXT, NOW()))
ON CONFLICT ("user", workspace) DO UPDATE
SET reported = CASE WHEN users_onboarding.reported ? sqlc.arg(step)::TEXT THEN users_onboarding.reported
                    ELSE users_onboarding.reported || jsonb_build_object(sqlc.arg(step)::TEXT, NOW()) END;

-- name: UnskipOnboardingStep :exec
UPDATE users_onboarding SET skipped = skipped - sqlc.arg(step)::TEXT
WHERE "user" = sqlc.arg(user_id)::UUID AND workspace = sqlc.arg(workspace)::UUID;

-- name: SetOnboardingDismissed :exec
--
-- Dismisses the checklist (keeping when it first was), or brings it back.
--
INSERT INTO users_onboarding ("user", workspace, dismissed_at)
VALUES (sqlc.arg(user_id)::UUID, sqlc.arg(workspace)::UUID,
        CASE WHEN sqlc.arg(dismissed)::BOOLEAN THEN NOW() END)
ON CONFLICT ("user", workspace) DO UPDATE
SET dismissed_at = CASE WHEN sqlc.arg(dismissed)::BOOLEAN THEN COALESCE(users_onboarding.dismissed_at, NOW()) END;

-- name: CompleteOnboarding :one
--
-- Marks the checklist completed, the first time only. Returns when.
--
INSERT INTO users_onboarding ("user", workspace, completed_at)
VALUES (sqlc.arg(user_id)::UUID, sqlc.arg(workspace)::UUID, NOW())
ON CONFLICT ("user", workspace) DO UPDATE
SET completed_at = COALESCE(users_onboarding.completed_at, NOW())
RETURNING completed_at::TIMESTAMPTZ;

-- name: ResetOnboarding :exec
--
-- Starts a member's checklist in a workspace over: what they skipped,
-- dismissed and completed is forgotten, as for a new member (no row).
--
DELETE FROM users_onboarding WHERE "user" = sqlc.arg(user_id)::UUID AND workspace = sqlc.arg(workspace)::UUID;
