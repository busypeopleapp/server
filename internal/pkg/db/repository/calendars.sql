--
-- Calendars (`calendars`, `calendars_events`, `calendars_prefs`). See
-- internal/pkg/calendars/README.md
--

-- name: InsertCalendar :one
INSERT INTO calendars (workspace, kind, owner, name, color, visibility, members_can_edit, no_overlap, description)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(kind)::calendar_kind,
    sqlc.narg(owner)::UUID,
    sqlc.narg(name)::TEXT,
    sqlc.narg(color)::TEXT,
    sqlc.arg(visibility)::calendar_visibility,
    sqlc.arg(members_can_edit)::BOOLEAN,
    sqlc.arg(no_overlap)::BOOLEAN,
    sqlc.narg(description)::TEXT
)
RETURNING *;

-- name: EnsureDefaultCalendar :exec
--
-- Creates a user's default calendar (private, never renamed) unless they
-- have one.
--
INSERT INTO calendars (workspace, kind, owner, is_default, visibility)
VALUES (sqlc.arg(workspace)::UUID, 'personal', sqlc.arg(owner)::UUID, TRUE, 'private')
ON CONFLICT (workspace, owner) WHERE is_default DO NOTHING;

-- name: DefaultCalendarID :one
--
-- A user's default calendar, made if they have none (private, never
-- renamed).
--
WITH created AS (
    INSERT INTO calendars (workspace, kind, owner, is_default, visibility)
    VALUES (sqlc.arg(workspace)::UUID, 'personal', sqlc.arg(owner)::UUID, TRUE, 'private')
    ON CONFLICT (workspace, owner) WHERE is_default DO NOTHING
    RETURNING id
)
SELECT id FROM created
UNION ALL
SELECT c.id FROM calendars c
WHERE c.workspace = sqlc.arg(workspace)::UUID AND c.owner = sqlc.arg(owner)::UUID AND c.is_default
LIMIT 1;

-- name: SelectCalendar :one
SELECT * FROM calendars WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID;

-- name: SelectCalendarForUpdate :one
SELECT * FROM calendars WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID FOR UPDATE;

-- name: SelectUserCalendars :many
--
-- The calendars a user lists: their own, the others they subscribed to (a
-- prefs row: shared calendars, members' calendars), and the shared ones
-- they manage (`manager`: a workspace admin), with their prefs. Their own
-- come first (the default one first), then the shared ones, then the
-- others.
--
SELECT c.*,
    COALESCE(p.hidden, FALSE)::BOOLEAN AS pref_hidden,
    p.color AS pref_color,
    (p.calendar IS NOT NULL)::BOOLEAN AS subscribed
FROM calendars c
LEFT JOIN calendars_prefs p
    ON p.workspace = c.workspace AND p.calendar = c.id AND p."user" = sqlc.arg(user_id)::UUID
WHERE c.workspace = sqlc.arg(workspace)::UUID
  AND (c.owner = sqlc.arg(user_id)::UUID OR p.calendar IS NOT NULL
       OR (c.kind = 'shared' AND sqlc.arg(manager)::BOOLEAN))
ORDER BY (c.owner IS NOT DISTINCT FROM sqlc.arg(user_id)::UUID) DESC, c.is_default DESC, c.kind, c.created_at, c.id;

-- name: SelectOwnerCalendars :many
--
-- A user's personal calendars, the default one first.
--
SELECT * FROM calendars
WHERE workspace = sqlc.arg(workspace)::UUID AND owner = sqlc.arg(owner)::UUID
ORDER BY is_default DESC, created_at, id;

-- name: LockCalendarOwner :exec
--
-- Serializes the calendar creations of a user (or of a workspace's shared
-- calendars, with the workspace as owner), for their limit.
--
SELECT pg_advisory_xact_lock(hashtextextended('calendars:' || sqlc.arg(owner)::UUID::TEXT, 0));

-- name: CountOwnerCalendars :one
SELECT COUNT(*) FROM calendars WHERE workspace = sqlc.arg(workspace)::UUID AND owner = sqlc.arg(owner)::UUID;

-- name: CountSharedCalendars :one
SELECT COUNT(*) FROM calendars WHERE workspace = sqlc.arg(workspace)::UUID AND kind = 'shared';

-- name: UpdateCalendar :one
--
-- Changes what is given (NULL: no change). An empty color clears it;
-- `clear_name` clears the name (a default calendar's).
--
UPDATE calendars SET
    name             = CASE WHEN sqlc.arg(clear_name)::BOOLEAN THEN NULL ELSE COALESCE(sqlc.narg(name)::TEXT, name) END,
    color            = CASE WHEN sqlc.narg(color)::TEXT = '' THEN NULL ELSE COALESCE(sqlc.narg(color)::TEXT, color) END,
    visibility       = COALESCE(sqlc.narg(visibility)::calendar_visibility, visibility),
    members_can_edit = COALESCE(sqlc.narg(members_can_edit)::BOOLEAN, members_can_edit),
    no_overlap       = COALESCE(sqlc.narg(no_overlap)::BOOLEAN, no_overlap),
    description      = CASE WHEN sqlc.narg(description)::TEXT = '' THEN NULL
                            ELSE COALESCE(sqlc.narg(description)::TEXT, description) END,
    updated_at       = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
RETURNING *;

-- name: DeleteCalendar :execrows
DELETE FROM calendars WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID AND NOT is_default;

-- name: UpsertCalendarPrefs :exec
INSERT INTO calendars_prefs (workspace, calendar, "user", hidden, color)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(calendar)::UUID,
    sqlc.arg(user_id)::UUID,
    sqlc.arg(hidden)::BOOLEAN,
    sqlc.narg(color)::TEXT
)
ON CONFLICT (workspace, calendar, "user") DO UPDATE SET hidden = EXCLUDED.hidden, color = EXCLUDED.color;

-- name: SubscribeCalendar :one
--
-- Adds a calendar to a user's list, keeping their prefs when it is there.
--
INSERT INTO calendars_prefs (workspace, calendar, "user")
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(calendar)::UUID, sqlc.arg(user_id)::UUID)
ON CONFLICT (workspace, calendar, "user") DO UPDATE SET hidden = calendars_prefs.hidden
RETURNING hidden, color;

-- name: SelectSharedCalendars :many
--
-- The shared calendars of a workspace, by name, with whether a user
-- subscribed to them and their prefs. `search` matches the names the user
-- may read: those of public calendars, all of them for a manager.
--
SELECT c.*,
    COALESCE(p.hidden, FALSE)::BOOLEAN AS pref_hidden,
    p.color AS pref_color,
    (p.calendar IS NOT NULL)::BOOLEAN AS subscribed,
    COUNT(1) OVER() AS full_count
FROM calendars c
LEFT JOIN calendars_prefs p
    ON p.workspace = c.workspace AND p.calendar = c.id AND p."user" = sqlc.arg(user_id)::UUID
WHERE c.workspace = sqlc.arg(workspace)::UUID AND c.kind = 'shared'
  AND (sqlc.narg(search)::TEXT IS NULL
       OR ((c.visibility = 'public' OR sqlc.arg(manager)::BOOLEAN)
           AND c.name ILIKE '%' || sqlc.narg(search)::TEXT || '%' ESCAPE '\'))
ORDER BY LOWER(c.name), c.id
LIMIT sqlc.arg(lim)::INTEGER OFFSET sqlc.arg(off)::INTEGER;

-- name: DeleteCalendarPrefs :exec
DELETE FROM calendars_prefs
WHERE workspace = sqlc.arg(workspace)::UUID AND calendar = sqlc.arg(calendar)::UUID
  AND "user" = sqlc.arg(user_id)::UUID;

-- Events ---------------------------------------------------------------------

-- name: InsertCalendarEvent :one
INSERT INTO calendars_events (
    workspace, id, calendar, uid, parent, recurrence_id, starts_at, ends_at, last_ends_at, time_zone, all_day,
    busy, private, status, rrule, exdates, title, description, location, created_by, call_enabled,
    created_via_app, created_via_app_name, updated_via_app, updated_via_app_name
)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(id)::UUID,
    sqlc.arg(calendar)::UUID,
    sqlc.arg(uid)::TEXT,
    sqlc.narg(parent)::UUID,
    sqlc.narg(recurrence_id)::TIMESTAMPTZ,
    sqlc.arg(starts_at)::TIMESTAMPTZ,
    sqlc.arg(ends_at)::TIMESTAMPTZ,
    sqlc.narg(last_ends_at)::TIMESTAMPTZ,
    sqlc.arg(time_zone)::TEXT,
    sqlc.arg(all_day)::BOOLEAN,
    sqlc.arg(busy)::BOOLEAN,
    sqlc.arg(private)::BOOLEAN,
    sqlc.arg(status)::calendar_event_status,
    sqlc.narg(rrule)::TEXT,
    sqlc.arg(exdates)::TIMESTAMPTZ[],
    sqlc.arg(title)::TEXT,
    sqlc.arg(description)::TEXT,
    sqlc.arg(location)::TEXT,
    sqlc.narg(created_by)::UUID,
    sqlc.arg(call_enabled)::BOOLEAN,
    sqlc.narg(via_app)::UUID,
    sqlc.narg(via_app_name)::TEXT,
    sqlc.narg(via_app)::UUID,
    sqlc.narg(via_app_name)::TEXT
)
RETURNING *;

-- name: SelectCalendarEvent :one
SELECT * FROM calendars_events WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID;

-- name: SelectCalendarEventForUpdate :one
SELECT * FROM calendars_events WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID FOR UPDATE;

-- name: SelectCalendarEventOverride :one
SELECT * FROM calendars_events
WHERE workspace = sqlc.arg(workspace)::UUID AND parent = sqlc.arg(parent)::UUID
  AND recurrence_id = sqlc.arg(recurrence_id)::TIMESTAMPTZ;

-- name: SelectCalendarEventsInRange :many
--
-- A calendar's events and series with an occurrence that may fall in
-- [from, to): those starting before `to` whose last occurrence ends after
-- `from`, or never ends.
--
SELECT * FROM calendars_events
WHERE workspace = sqlc.arg(workspace)::UUID AND calendar = sqlc.arg(calendar)::UUID AND parent IS NULL
  AND starts_at < sqlc.arg(range_to)::TIMESTAMPTZ
  AND (last_ends_at IS NULL OR last_ends_at > sqlc.arg(range_from)::TIMESTAMPTZ)
ORDER BY starts_at, id
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: SelectCalendarEventOverrides :many
--
-- The changed occurrences of these series, and those of the calendar
-- moved into [from, to).
--
SELECT * FROM calendars_events
WHERE workspace = sqlc.arg(workspace)::UUID AND calendar = sqlc.arg(calendar)::UUID AND parent IS NOT NULL
  AND (
      parent = ANY(sqlc.arg(parents)::UUID[])
      OR (starts_at < sqlc.arg(range_to)::TIMESTAMPTZ AND ends_at > sqlc.arg(range_from)::TIMESTAMPTZ)
  )
ORDER BY starts_at, id;

-- name: CountCalendarEvents :one
SELECT COUNT(*) FROM calendars_events
WHERE workspace = sqlc.arg(workspace)::UUID AND calendar = sqlc.arg(calendar)::UUID AND parent IS NULL;

-- name: UpdateCalendarEvent :one
--
-- Replaces what an event says (the domain merged the change), and bumps
-- its revision.
--
UPDATE calendars_events SET
    starts_at    = sqlc.arg(starts_at)::TIMESTAMPTZ,
    ends_at      = sqlc.arg(ends_at)::TIMESTAMPTZ,
    last_ends_at = sqlc.narg(last_ends_at)::TIMESTAMPTZ,
    time_zone    = sqlc.arg(time_zone)::TEXT,
    all_day      = sqlc.arg(all_day)::BOOLEAN,
    busy         = sqlc.arg(busy)::BOOLEAN,
    private      = sqlc.arg(private)::BOOLEAN,
    status       = sqlc.arg(status)::calendar_event_status,
    rrule        = sqlc.narg(rrule)::TEXT,
    exdates      = sqlc.arg(exdates)::TIMESTAMPTZ[],
    title        = sqlc.arg(title)::TEXT,
    description  = sqlc.arg(description)::TEXT,
    location     = sqlc.arg(location)::TEXT,
    call_enabled = sqlc.arg(call_enabled)::BOOLEAN,
    revision     = revision + 1,
    updated_via_app      = sqlc.narg(via_app)::UUID,
    updated_via_app_name = sqlc.narg(via_app_name)::TEXT,
    updated_at   = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
RETURNING *;

-- name: SetOccurrencesCallEnabled :exec
--
-- The changed occurrences of a series have a call as it does, but the
-- all-day ones.
--
UPDATE calendars_events SET call_enabled = sqlc.arg(call_enabled)::BOOLEAN AND NOT all_day
WHERE workspace = sqlc.arg(workspace)::UUID AND parent = sqlc.arg(parent)::UUID;

-- name: DeleteCalendarEvent :execrows
DELETE FROM calendars_events WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID;

-- name: DeleteCalendarEventOverridesFrom :exec
--
-- Drops the changed occurrences of a series from `from` on (a series cut
-- there).
--
DELETE FROM calendars_events
WHERE workspace = sqlc.arg(workspace)::UUID AND parent = sqlc.arg(parent)::UUID
  AND recurrence_id >= sqlc.arg(range_from)::TIMESTAMPTZ;

-- name: SelectOwnerEventsInRange :many
--
-- The events and series of a user's personal calendars that may have an
-- occurrence in [from, to).
--
SELECT e.* FROM calendars_events e
JOIN calendars c ON c.workspace = e.workspace AND c.id = e.calendar
WHERE e.workspace = sqlc.arg(workspace)::UUID AND c.owner = sqlc.arg(owner)::UUID AND c.kind = 'personal'
  AND e.parent IS NULL
  AND e.starts_at < sqlc.arg(range_to)::TIMESTAMPTZ
  AND (e.last_ends_at IS NULL OR e.last_ends_at > sqlc.arg(range_from)::TIMESTAMPTZ)
ORDER BY e.starts_at, e.id
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: SelectOwnerEventOverrides :many
--
-- The changed occurrences of these series, and those of a user's personal
-- calendars moved into [from, to).
--
SELECT e.* FROM calendars_events e
JOIN calendars c ON c.workspace = e.workspace AND c.id = e.calendar
WHERE e.workspace = sqlc.arg(workspace)::UUID AND c.owner = sqlc.arg(owner)::UUID AND c.kind = 'personal'
  AND e.parent IS NOT NULL
  AND (
      e.parent = ANY(sqlc.arg(parents)::UUID[])
      OR (e.starts_at < sqlc.arg(range_to)::TIMESTAMPTZ AND e.ends_at > sqlc.arg(range_from)::TIMESTAMPTZ)
  )
ORDER BY e.starts_at, e.id;
