-- name: SelectTeamGroups :many
--
-- The groups of a workspace a user is in, by name, with their number of
-- active workspace members.
--
SELECT
    g.id,
    g.name,
    (SELECT COUNT(1)
     FROM workspaces_groups_members gm2
     JOIN users_workspaces uw ON uw."user" = gm2."user" AND uw.workspace = g.workspace AND uw.active IS TRUE
     WHERE gm2."group" = g.id) AS members_count
FROM workspaces_groups_members gm
JOIN workspaces_groups g ON g.id = gm."group"
WHERE gm."user" = sqlc.arg(user_id)::UUID
  AND g.workspace = sqlc.arg(workspace)::UUID
ORDER BY LOWER(g.name), g.id;

-- name: SelectTeamProjects :many
--
-- The projects of a workspace a user is a member of that are not
-- archived, by name, with their number of active workspace members.
--
SELECT
    p.id,
    p.slug,
    p.name,
    (SELECT COUNT(1)
     FROM projects_members up2
     JOIN users_workspaces uw ON uw."user" = up2."user" AND uw.workspace = p.workspace AND uw.active IS TRUE
     WHERE up2.project = p.id) AS members_count
FROM projects_members up
JOIN projects p ON p.id = up.project
WHERE up."user" = sqlc.arg(user_id)::UUID
  AND p.workspace = sqlc.arg(workspace)::UUID
  AND p.archived_at IS NULL
ORDER BY LOWER(p.name), p.id;

-- name: SelectTeamMembers :many
--
-- The active workspace members of these groups and projects, at most
-- `max_members` of each, by last name, first name and email.
--
WITH m AS (
    SELECT gm."group" AS team, gm."user"
    FROM workspaces_groups_members gm
    WHERE gm."group" = ANY(sqlc.arg(groups)::UUID[])
    UNION ALL
    SELECT up.project AS team, up."user"
    FROM projects_members up
    WHERE up.project = ANY(sqlc.arg(projects)::UUID[])
), ranked AS (
    SELECT
        m.team,
        m."user",
        ROW_NUMBER() OVER (
            PARTITION BY m.team
            ORDER BY COALESCE(unw.last_name, uni.last_name) ASC NULLS LAST,
                     COALESCE(unw.first_name, uni.first_name) ASC NULLS LAST,
                     u.email ASC
        ) AS position
    FROM m
    JOIN users_workspaces uw ON uw."user" = m."user" AND uw.workspace = sqlc.arg(workspace)::UUID AND uw.active IS TRUE
    JOIN users u ON u.id = m."user"
    LEFT JOIN users_names unw ON unw."user" = u.id AND unw.workspace = sqlc.arg(workspace)::UUID
    LEFT JOIN users_names uni ON uni."user" = u.id AND uni.workspace IS NULL
)
SELECT ranked.team, ranked."user"
FROM ranked
WHERE ranked.position <= sqlc.arg(max_members)::BIGINT
ORDER BY ranked.team, ranked.position;

-- name: SelectTeamPeople :many
--
-- The distinct active workspace members of these groups and projects but
-- one user, those sharing the most of them first, then by last name,
-- first name and email; at most `max_people`.
--
WITH shared AS (
    SELECT m."user", COUNT(1) AS teams
    FROM (
        SELECT gm."user"
        FROM workspaces_groups_members gm
        WHERE gm."group" = ANY(sqlc.arg(groups)::UUID[])
        UNION ALL
        SELECT up."user"
        FROM projects_members up
        WHERE up.project = ANY(sqlc.arg(projects)::UUID[])
    ) m
    WHERE m."user" <> sqlc.arg(user_id)::UUID
    GROUP BY m."user"
)
SELECT s."user"
FROM shared s
JOIN users_workspaces uw ON uw."user" = s."user" AND uw.workspace = sqlc.arg(workspace)::UUID AND uw.active IS TRUE
JOIN users u ON u.id = s."user"
LEFT JOIN users_names unw ON unw."user" = u.id AND unw.workspace = sqlc.arg(workspace)::UUID
LEFT JOIN users_names uni ON uni."user" = u.id AND uni.workspace IS NULL
ORDER BY s.teams DESC,
         COALESCE(unw.last_name, uni.last_name) ASC NULLS LAST,
         COALESCE(unw.first_name, uni.first_name) ASC NULLS LAST,
         u.email ASC
LIMIT sqlc.arg(max_people)::INTEGER;
