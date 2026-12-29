# calendars

Calendars of workspaces: personal ones, shared ones (a meeting room...) and project ones, their events and repeating events, and the busy view of private calendars. Served over REST by the [calendars resource](../rest/resources/calendars/README.md).

## Workspace switch

The workspace setting `calendars.enabled` (on by default) turns calendars on; `calendars.free_slot_minutes` is the default length of a [free slot search](#next-free-slot). Off, every method returns `ErrDisabled`, and nothing is deleted: calendars and events come back when it is turned on again. It needs the [plan](../plans/README.md) feature `calendars` (`PlanFeature`): a workspace whose plan leaves it out reads the setting as off, whatever is stored. Syncing calendars with calendar apps ([feeds](#feeds) and [CalDAV](#caldav)) needs the workspace setting `calendars.sync` (`WorkspaceSync`, on by default), which needs the plan feature `calendars_sync` (`SyncPlanFeature`); members read both through the workspace settings, which tell why it is off (`unavailable_reason`). Without it, `CreateFeed` and `CreateAppPassword` return `ErrNotInPlan` when the plan is the reason (read through the `Plans` dependency), `ErrSyncDisabled` when the workspace's admins turned it off, and the existing feeds and app passwords stop working at once, kept until it is back (a plan change applies within the minute the plan of a workspace is cached). Reading and revoking them stay allowed. A workspace without a plan has both features.

## Calendars

| Kind       | Owned by                          | Managed by (`CanManage`) | Events changed by (`CanEdit`)                            |
|------------|-----------------------------------|--------------------------|----------------------------------------------------------|
| `personal` | a member                          | its owner                | its owner                                                |
| `shared`   | the workspace (a meeting room...) | the workspace admins     | the workspace admins; every member with `MembersCanEdit` |
| project    | not stored: built from a project  | nobody (read-only)       | nobody: it changes with the project                      |

- **Default calendar.** Every member has one personal default calendar, created the first time they list theirs (`Calendars`). It can be renamed, not deleted (`ErrDefaultCalendar`). Never renamed, its name is empty (clients show their own "Default"); an empty name in `UpdateCalendar` clears it again (other calendars need one, `ErrInvalidCalendar`).
- **Limits.** [`MaxCalendars`](calendar.go) personal calendars per member (10, the default one included), [`MaxSharedCalendars`](calendar.go) shared ones per workspace (100): `ErrTooManyCalendars`, checked under an advisory lock.
- **Visibility.** A calendar is `public` (members see its events) or `private` (members see only when it is busy, and not its name). New personal calendars are private, new shared ones public. Workspace admins have no exception on someone's private calendar.
- **Shared options.** `MembersCanEdit` lets every member change the events. `NoOverlap` refuses a busy event that overlaps another busy one (`ErrOverlap`), within [`MaxRange`](recurrence.go) of its start; checked under the calendar's row lock.
- **Subscriptions.** Shared calendars are opt-in. `Calendars` lists the member's own calendars, the shared ones they subscribed to and those they manage (workspace admins), and the members' calendars they subscribed to. `SharedCalendars` lists every shared calendar of the workspace, by name, a page at a time, searchable by the names the member may read, with `Subscribed` (`MemberCalendars` lists a member's, to pick from). `Subscribe` adds a calendar to the list, keeping the member's prefs; `RemovePrefs` unsubscribes. Creating a shared calendar subscribes its creator. A subscription is a `calendars_prefs` row: prefs are per member, hidden and a color of their own, and `SetPrefs` subscribes too.
- **What follows subscriptions.** The list, and the calendars of [CalDAV](#caldav) accounts. Nothing else: reading a calendar's events goes by access, [stats](#period-stats) count the member's own calendars and the invitations they accepted, invitations show in their default calendar, and an [.ics feed](#feeds) of a shared calendar works whether they subscribed or not.
- **Description.** Any calendar has an optional description (up to [`MaxCalendarDescriptionLength`](calendar.go), 1,000 characters; empty clears it), hidden with the name on a private calendar read as busy slots.

## Events

| Field                 | Meaning                                                                                                   |
|-----------------------|-----------------------------------------------------------------------------------------------------------|
| `Start`, `End`        | Instants, `End` excluded. All-day events are kept as dates at UTC midnight (`TimeZone` UTC).              |
| `TimeZone`            | IANA time zone a series repeats in, so 9:00 stays 9:00 across a change of time (UTC by default).          |
| `Busy`                | Makes the calendar busy (true by default, false for all-day events).                                      |
| `Private`             | Shown as a busy slot only, to anyone but who manages the calendar (`Masked` on a read).                   |
| `Status`              | `confirmed`, `tentative` or `cancelled`.                                                                  |
| `Recurrence`          | RFC 5545 repeat rule (RRULE), at most hourly (`ErrInvalidRecurrence`); `ExDates` the occurrences skipped. |
| `CallEnabled`         | The event, or each occurrence of the series, has a [call](#calls-of-events); never an all-day event.      |
| `meeting`, `call_url` | Columns kept for later (a BusyPeople meeting, an external call link); not read or written yet.            |

Limits: [`MaxEvents`](event.go) per calendar (50,000, a series counting once), a title of 200 characters, a place of 500, a description of 10,000.

A workspace may refuse events outside its [working hours](../workhours/README.md) (`workhours.ErrOutsideWorkHours`, but for its exempt members): creating an event, or changing its times, is refused unless it lies within one working range of its day. All-day events and events over several local days are always allowed; for a series, only its first occurrence is checked.

### Repeating events

A series keeps its rule and is expanded when read ([`Occurrences`](recurrence.go), with [rrule-go](https://github.com/teambition/rrule-go)), within a range of at most [`MaxRange`](recurrence.go) (366 days) and [`MaxOccurrences`](recurrence.go) (5,000, the earliest). `LastEnd`, when the last occurrence ends (none for an endless series), lets a range read only the series that may reach it. The rule expands in the series' `TimeZone`; the times of every occurrence (`Start`, `End`, `RecurrenceID`) are then given in UTC, as those of single events.

An occurrence changed on its own is a row of its own: its `Parent` the series, its `RecurrenceID` its original start. It replaces that occurrence of the series.

`UpdateEvent` and `DeleteEvent` take a scope for a series, and the occurrence's original start for `one` and `following`:

| Scope       | Update                                                                                     | Delete                                                    |
|-------------|--------------------------------------------------------------------------------------------|-----------------------------------------------------------|
| `all`       | the series; new times or rule drop its skipped and changed occurrences                     | the series, with its changed occurrences                  |
| `one`       | that occurrence, made a row of its own the first time                                      | that occurrence: skipped (`ExDates`), its own row deleted |
| `following` | the series ends before it (by count or until), and a new series (returned) goes on from it | the series ends before it                                 |

Given an occurrence's own row, a change applies to that occurrence (`one`) unless told otherwise. A start the series has no occurrence at is `ErrInvalidOccurrence`. Changed occurrences after a cut go with the old series.

## Invitations

The creator of an event is its organizer (`CreatedBy`). They invite members of the workspace (`EventParams.Attendees`, `UpdateEventParams.Attendees`): active members only, at most [`MaxAttendees`](attendees.go) (100), themselves left out (`ErrInvalidAttendees`). Only the organizer changes the list, and only for the whole event (scope `all`). People outside the workspace are invited [by email](#people-invited-by-email). No other time is proposed.

- **Answers.** An attendee answers with `Answer`: `accepted`, `tentative` or `declined` (`ErrInvalidAnswer` otherwise), with a comment of up to 500 characters, for all of the event or for one occurrence of a series (`occurrence`, its original start). Until they answer, it is `needs_action`. `RemoveInvitation` takes it out of their calendar, declining it; answering shows it again. Answering an event one is not invited to is `ErrNotInvited`.
- **Listing them.** `Invitations` lists the occurrences of the events the actor is invited to in a range, by start, with the whole event and their answer to each (theirs to the occurrence, else to all of it), optionally only those answered one of some answers (`ErrInvalidAnswer` for an unknown one). Cancelled events are left out; removed invitations are declined ones.
- **In their calendar.** An invitation shows in the attendee's default calendar, as the organizer's event, not a copy: `Events` on a default calendar adds the events its owner is invited to (but removed and cancelled ones), marked `Invitation`, with the owner's `Answer` to each occurrence (theirs to the occurrence, else to all of it). Only `accepted` and `tentative` make it busy.
- **Bots.** The bot of an integration that joins calls (`integrations.Directory.CallBots`) may be invited too, one at most (`ErrTooManyBots`), beside the 100 people. The server accepts for it at once, also after a change of the times, without mail nor notification; its integration hears `event.invited`. It is invited to [the calls of the event](#bots).
- **Who sees what.** Attendees read the whole event (`Event`), even on a private calendar, and the attendees with every answer (`Attendees`, `OccurrenceAnswers`); so do the organizer and who manages the calendar. Others reading an attendee's calendar get busy slots only of their invitations.
- **On the primary.** `EventInTx` reads an event as `Event` does, in a transaction on the primary, for a caller reacting to a change in its transaction (the [integrations](../integrations/README.md) events), which the read replica may not have yet.
- **Changes.** A change of the times or the rule asks every attendee again (`needs_action`): of the whole event, of the occurrence changed, or of the new series a `following` change starts (which takes the attendees). A change of the title, place, description or status keeps the answers.
- **Mails.** In the transaction of the change, when mailing is on, attendees (but who acts) get a mail ([`mails.CalendarEvent`](../mailing/mails/calendar_event.go)): invited, changed (asked to answer again when the time changed), or cancelled (the event, occurrences, or their invitation). Its link opens the event in the recipient's default calendar, `/calendar/{calendar}/events/{event}` in the workspace (`/calendar/{calendar}` for a cancellation); the default calendar is made if they have none.
- **Notifications.** In the transaction of the change, through [notifications](../notifications/README.md), with identifiers only:
  - `calendar.invitation` (`NotificationInvitation`) to the members invited, at creation or added later, from the organizer: `{event, calendar}`, the event's own calendar. One per member and event (key `calendar.invitation:{event}`), refreshed when they are invited again.
  - `calendar.answer` (`NotificationAnswer`) to the organizer when an attendee answers, or removes the invitation (a decline), from the attendee: `{event, calendar, attendee?, external?, answer, occurrence?}` (`external`, `{id, email}`, instead of `attendee` for someone invited by email), `occurrence` the original start of the one answered on its own. One per attendee and event, or occurrence (key `calendar.answer:{event}:{attendee}[:{unix}]`), refreshed when they change their answer.
  - `calendar.guest_waiting` (`NotificationGuestWaiting`) to the organizer when someone invited by email [waits in the call](#who-joins-among-the-people-invited-by-email), from nobody: `{event, calendar, external, occurrence?}` (`external`, `{id, email}`), `occurrence` the original start of the one of a series they wait in. One per person and occurrence (key `calendar.guest_waiting:{event}:{external}:{unix}`), never refreshed.
  - They read in the notification emails (`DescribeInvitation`, `DescribeAnswer`, `DescribeGuestWaiting`): "Ann invited you to Review", "Bob accepted Review", "...declined...", "...answered maybe to...", "cleo@example.com was waiting in the call of Review".
- **Pending.** `PendingInvitations` counts the events and series a member is invited to and has not answered, not cancelled, from 180 days back to 366 ahead, each once, as `Invitations` lists them; 0 when calendars are off (Home).

### People invited by email

The organizer also invites people who are not members of the workspace, by their address (`EventParams.External`, `UpdateEventParams.External`, [external.go](external.go)). They need no account, get no access to the workspace, and answer with the links of their mail. It needs mailing (`guests.ErrNoMailing`); with the members, they are at most `MaxAttendees`.

- **Addresses.** Trimmed, in lower case, each once ([`guests.CleanAddresses`](../guests/README.md#addresses); `guests.AddressesError` names those that are not one). The address of an active member of this workspace is refused, named (`guests.MembersError`): they are invited as a member. An account elsewhere on the instance is not told.
- **Sending limits.** Who is newly invited counts in the [daily limits](../guests/README.md#sending-limits) (`guests.LimitError`); mails of changes and cancellations do not, but an address getting too many of them in a day is not mailed the next ones.
- **Mails.** Invited, changed (when the time, rule, title, place or status changed, never for the description alone) or cancelled ([`mails.CalendarExternalEvent`](../mailing/mails/calendar_event.go)), in the organizer's language, with the links Yes, Maybe and No, and the event as an iCalendar file: `METHOD:PUBLISH`, so calendar apps show no buttons of their own, the event's UID, and its `Revision` as `SEQUENCE`. The file holds the whole series with its changed occurrences, and, for who may join its call, [their link](#who-joins-among-the-people-invited-by-email). Neither the mail nor the file tells the description, who else is invited, or a member's address.
- **Links.** `/guest/event?locale=<locale>#t=<token>&a=yes|maybe|no`. Each mail has its own token (32 random bytes), kept as a SHA-256 hash (`calendars_external_links`); every one keeps working. Opening a link records nothing.
- **Reading and answering.** `EventByLink` gives the event and their answer, with a `LinkState`; `AnswerByLink` answers all of the event, with a comment of up to 500 characters and the `Revision` read (`ErrEventChanged` if it changed since). It notifies the organizer and publishes `event.answered`, as a member's answer does.
- **Changes.** A change of the times or the rule asks them again; a change of one occurrence only tells them. A `following` change copies them to the new series, with a new link; the old link keeps opening the old series.
- **Withdrawn or deleted.** Who leaves the list, or whose event is deleted, gets a cancellation. Their row stays without its event, with its title, so that the link says it is cancelled.
- **Kept for a time.** Their row, answer and links are deleted some days after the event is over, deleted, or their invitation withdrawn (see [retention](../guests/README.md#retention)); the link is then unknown.
- **Who sees them.** `Event.External`, for who sees the attendees, on occurrences too.

| `LinkState` | When                                                           | Takes an answer |
|-------------|----------------------------------------------------------------|-----------------|
| `active`    | The event is to come                                           | yes             |
| `changed`   | Its time changed since they answered                           | yes             |
| `cancelled` | The event is cancelled or deleted, or the invitation withdrawn | no              |
| `passed`    | The event, or the last occurrence of a series, is over         | no              |
| `read_only` | The [workspace](../workspaces/README.md#states) is read-only   | no              |

`ErrNoSuchLink` is an unknown link; `ErrLinkUnavailable` one whose workspace is locked, or has no calendars anymore.

## Calls of events

An event with `CallEnabled` has a call, held by [chats](../chats/README.md#calls-of-calendar-events): members meet in it without a chat ([calls.go](calls.go)). Off by default, it is turned on or off by whoever may change the event, for the whole series, and needs the workspace's chats (`ErrCallsDisabled`). Each occurrence of a series has its own call, named by its original start.

- **Who.** The event's creator and its attendees (`ErrNotInvited` for anyone else, workspace admins included).
- **When.** From [`CallOpensBefore`](calls.go) (15 min) its start to [`CallOpenAfter`](calls.go) (12 h) its end, by the times of the occurrence, changed on its own or not. People in it then stay when it closes.

| Method      | Effect                                                                                                                   |
|-------------|--------------------------------------------------------------------------------------------------------------------------|
| `EventCall` | where it stands: `early`, `open` (nobody is in it), `ongoing` or `over`, when it opens and closes, and the call going on |
| `StartCall` | starts it, or joins the one going on: `CallNotOpenError` before it opens, `ErrCallOver` after                            |
| `JoinCall`  | joins the one going on (`chats.ErrNoSuchCall` without one)                                                               |
| `LeaveCall` | a device leaves; the call ends with the last member, and may be started again while it is open                           |
| `EndCall`   | ends it for everyone: who started it and the event's creator                                                             |

Turning the call off, cancelling or deleting the event (or the occurrence) ends its calls going on, in the same transaction. A change of this occurrence and the following ones takes theirs to the new series. Moving an event leaves the people in its call where they are.

### Bots

A [bot](../chats/README.md#bots-in-calls) among the attendees is invited by the server when a call of the event starts, in the name of the event's creator. The creator, even when they are not in the call, and who started it invite a bot by hand (`InviteBot`) and remove it (`RemoveBot`): a bot removed is not invited by itself again to the calls of that occurrence. `CallConsents` and `AnswerCallBot` are for each person in the call. The rules are those of the chats ([bots.go](bots.go)).

### Who joins among the people invited by email

They join as [guests](../guests/README.md#calls-of-events) ([calls_guests.go](calls_guests.go)), while the workspace has guest access; members never need it. The organizer chooses them (`ExternalInvite.CanJoinCall`), `guests.MaxCallGuests` (5) at most (`guests.ErrTooManyCallGuests`). `Event.CallJoiners` gives who may:

- nobody was chosen nor refused: all of them when they are 5 at most, none when they are more;
- someone was: those chosen only.

Their link is in the mail of the event, next to the answers. Someone let in later gets a mail with it alone ([`mails.GuestEventCallInvitation`](../mailing/mails/guest_call.go)), which the daily limits do not count, and the calendar file. It opens each call from its start, not before as for members, to 12 h after its end, and none without a member in it. `GuestEventCall` tells which: the one going on, else the last started that is still open, else when the next one opens.

Each change of the event gives the guests package who may join now, in its transaction. A change of this occurrence and the following ones gives them another link, for the new series.

While one who gave their name waits in a call open to them, nobody from the workspace being in it, the guests package tells it (`GuestWaiting`) each time they read the call: the organizer gets a [`calendar.guest_waiting`](#invitations) notification, once per person and occurrence. Their reads repeated while they wait are let go through the cache (`calendars_guest_waiting:{event}:{guest}:{unix}`, 5 minutes) before any query; `GuestEventCall` gives the occurrence (`Occurrence`). Nothing is told when the organizer's account is gone, or for someone the event no longer invites.

The link is in their calendar file too ([external_file.go](external_file.go)): as the `URL` of the event and in its `DESCRIPTION`, since not every calendar app shows a `URL`. A file replaces the event in their calendar app, so each one sent later, the cancellation of an occurrence included, has a link again: a new one, as the tokens of the former are not kept, which go on working. Neither an event cancelled nor an all-day occurrence has it.

## What readers see

| Calendar                  | Its managers | Other members                                                        |
|---------------------------|--------------|----------------------------------------------------------------------|
| public                    | everything   | the events, private ones as busy slots                               |
| private                   | everything   | busy slots only; `Event` is `ErrNoSuchEvent`                         |
| project (public project)  | -            | every member: milestones' and tasks' due dates, sprints              |
| project (private project) | -            | its members and the workspace admins (`ErrNoSuchProject` for others) |

A busy slot (`Occurrence.Details` nil) has a start, an end and a status: free and cancelled events are left out. The same rule applies to every read.

## Event cards

`Card` reads an event as another item shows it (an event card in a document), or one occurrence of a series (`occurrence`, its original start): its times, and the event as the reader sees it (the occurrence's own row when it was changed on its own). `BusyOnly` when the reader sees only the busy slot (a private calendar, or a private event, they do not manage and are not invited to), its texts left out; `Hidden` when they would see nothing (a free or cancelled event among those); `Cancelled` for a cancelled event or occurrence, or a skipped one. `ErrNoSuchEvent` when there is none, `ErrInvalidOccurrence` when the series has no occurrence at that start.

## Next free slot

`NextFree` finds the first slot when both a member and the actor are free, for any member of the workspace (`ErrNoSuchMember` for a user who is not an active member); the actor's own when they are the member. Only the slot is returned, never the events.

- **Length.** Given in minutes, 5 to [`MaxFreeSlotMinutes`](free.go) (1440), a multiple of 5 (`ErrInvalidDuration`); else the workspace setting `calendars.free_slot_minutes` (`WorkspaceFreeSlotMinutes`, 30 by default, same bounds), which every member reads in the settings list.
- **Search.** From `from` (now by default; `ErrInvalidFrom` beyond [`MaxRange`](recurrence.go) of now) rounded up to the next quarter of an hour, over [`FreeSlotSearchDays`](free.go) (30). Slots start on a quarter of an hour. `SearchedUntil` is the end of the search; no slot within it leaves `Start` and `End` nil.
- **Taken.** For each of the two, a slot is free only without any event: every event of their personal calendars, free ones included, and every invitation they did not decline, unanswered and tentative ones included (removed ones are declined). Series are expanded; cancelled occurrences are left out. An all-day event takes its whole days in its owner's profile time zone, or the workspace's when they have none.
- **Working hours.** The slot lies within one working range of the workspace's [schedule](../workhours/README.md), in its time zone (`workspace.time_zone`): it never crosses a break or spans two ranges. Without any range, any time counts. Exempt members follow the same hours: their exemption is about the restrictions only.

## Period stats

`Stats` counts a week (7 days from its start), month or year (from its 1st, else `ErrInvalidPeriod`) of the actor's own personal calendars, and of the invitations they accepted or answered tentatively, cut into local days (months for a year) in a time zone (`ErrInvalidTimeZone`). Shared calendars and other members' are left out.

- `Events`: the occurrences overlapping the period, series expanded with their skipped and changed occurrences, all-day ones included (by their dates), cancelled ones left out.
- `Hours`: the time busy timed occurrences take, clipped to the period, overlaps merged first: two overlapping one-hour meetings take 1.5 hours.
- `Buckets`: that time by local day (or month); an occurrence across midnight is split. Local midnights follow changes of time.

Figures are rounded to one decimal. A year reads the events of the actor's calendars in two queries (series and their changed occurrences), and counts in Go.

## Project calendars

`ProjectEvents` builds a project's calendar in a range from what the project has enabled: milestones' due dates (`milestone`), sprints as all-day items from their first to their last day (`sprint`, done once closed), and the due dates of all its tasks, archived ones left out (`task`, done once completed). Read-only: clients refresh it on the project's live events.

## Feeds

A member subscribes to a calendar from a calendar app with a secret `.ics` URL, read-only: editing from calendar apps is rejected by design.

- **Who exports what.** `CreateFeed` makes the actor's feed of a calendar (`FeedTarget.Calendar`) or of a project's (`FeedTarget.Project`), or replaces its token: only its owner exports a personal calendar; a shared one, anyone who reads its events (`ErrForbidden` for busy slots only); a project calendar, anyone who reads the project. One feed per member and calendar; `Feed` reads it, `DeleteFeed` revokes it (`ErrNoSuchFeed` when there is none).
- **The token.** 32 random bytes (base64url), returned once; only its SHA-256 is kept (`calendars_feeds`).
- **A fetch.** `FeedContent` reads the calendar as the feed's member would now: a workspace with calendars or their sync off (`calendars.sync`), a [locked](../workspaces/README.md#states) or deleted one, a member who left, or one who lost access get `ErrNoSuchFeed`, like an unknown token. Fetches are recorded (`LastUsedAt`, at most hourly).
- **What it holds.** An iCalendar document (RFC 5545, with [go-ical](https://github.com/emersion/go-ical)) of the events from a year ago to five years ahead, in the member's language:
  - series as series (`RRULE`, `EXDATE`), their changed occurrences with `RECURRENCE-ID`, times in the series' time zone (`TZID`, an IANA name, without `VTIMEZONE`), all-day events as dates;
  - private events the member does not manage as busy slots ("Busy", `CLASS:PRIVATE`, no details), free or cancelled ones left out, as in the busy view;
  - the organizer and attendees with their answers (`PARTSTAT`), as `urn:uuid:` addresses named by their workspace names, their nickname only when the workspace uses them (emails are not shared); an occurrence someone answered on its own is written as a changed occurrence, so its answers show;
  - in a default calendar, the invitations of its owner (`TRANSP:OPAQUE` once accepted or tentative);
  - for a project, its due dates and sprints as all-day items, ✓ when done.

## CalDAV

Members read their calendars from calendar apps over CalDAV, read-only, through the [caldav](../caldav/README.md) server. Editing from calendar apps is rejected by design.

- **App passwords.** `CreateAppPassword` makes a password of the actor for one workspace, named after the app or device it is for (up to 100 characters, `ErrInvalidAppPassword`), at most [`MaxAppPasswords`](app_passwords.go) (20, `ErrTooManyAppPasswords`). The password (32 random bytes, base64url) is returned once; only its SHA-256 is kept (`calendars_app_passwords`). `AppPasswords` lists them, `DeleteAppPassword` revokes one (`ErrNoSuchAppPassword`).
- **Signing in.** `DavSignIn` takes the member's email (any case) and an app password, and gives the account it reads as: `ErrDavUnauthorized` for an unknown password, another email, an inactive user, a member who left, a workspace with calendars or their sync off, or a [locked](../workspaces/README.md#states) or deleted one. Uses are recorded (`LastUsedAt`, at most hourly).
- **Calendars.** `DavCollections` lists the member's personal calendars (their default one made if needed), the shared ones in their list (subscribed or managed) they read in full (`AccessFull`), and the calendars of the projects they are a member of (`DavProjectPrefix` and the project id).
- **Content.** `DavSnapshot` reads a calendar as its [feed](#feeds) holds it, split into objects, one per UID: an event, or a series with its changed occurrences (no `METHOD`). An object's ETag hashes its content but `DTSTAMP`; the calendar's ctag and sync token hash its objects' names and ETags.
- **Sync.** Each snapshot keeps the state of its sync token (`calendars_sync_states`: object names and ETags, per member and calendar) for 30 days after the token was last given. `DavChanges` compares a snapshot with the state of an earlier token: objects changed or added, names gone; `ErrInvalidSyncToken` for a token not kept, and the client syncs in full. Any change shows, wherever it comes from: an event, an invitation, a project's task, a calendar made private.

## AI apps

Writes made with an AI app through MCP (see [viaapp](../viaapp/README.md)) are marked: an event stores the app it was created with (`Event.CreatedViaApp`) and the app of its last change (`Event.UpdatedViaApp`), which a change without one clears. Answers to invitations are not marked.

## Live events

Every change publishes a [`CalendarEvent`](../broker/messages/calendar_event.go) on `ChannelCalendars`, routed by workspace, in the transaction of the change: `calendar.created`, `calendar.updated`, `calendar.deleted`, `event.created`, `event.updated`, `event.deleted`, `event.answered`, with identifiers only: `{calendar, event, attendees}`, the attendees being whose calendars show the event too. [Calls of events](#calls-of-events) publish `event.call_started`, `event.call_updated` and `event.call_ended`, with `{calendar, event, occurrence, call}`. [realtime](../realtime/README.md#calendar-events) sends them to every socket of the workspace, and clients read the change back through REST, which shows each reader what they may see.

## Errors

| Error                         | When                                                                                                                                                       |
|-------------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `ErrDisabled`                 | The workspace does not have calendars                                                                                                                      |
| `ErrNotInPlan`                | Making a feed or an app password while the workspace's plan does not include `calendars_sync`                                                              |
| `ErrSyncDisabled`             | Making a feed or an app password while the workspace's admins turned `calendars.sync` off                                                                  |
| `ErrNoSuchCalendar`           | Unknown calendar                                                                                                                                           |
| `ErrNoSuchEvent`              | Unknown event, or one on a calendar the actor sees busy slots of only                                                                                      |
| `ErrNoSuchProject`            | Unknown project, or a private one the actor cannot read                                                                                                    |
| `ErrNoSuchFeed`               | No feed of the actor for that calendar; a feed fetch that cannot be served (unknown token, calendars or their sync off, workspace locked, access lost)     |
| `ErrNoSuchAppPassword`        | No app password of the actor with that id                                                                                                                  |
| `ErrTooManyAppPasswords`      | Past 20 app passwords                                                                                                                                      |
| `ErrInvalidAppPassword`       | A missing name, or longer than 100 characters                                                                                                              |
| `ErrDavUnauthorized`          | CalDAV credentials that do not sign in                                                                                                                     |
| `ErrInvalidSyncToken`         | A sync token whose state is not kept                                                                                                                       |
| `ErrForbidden`                | Changing what the actor may only read, or a private event they do not manage; exporting a calendar they may not export                                     |
| `ErrDefaultCalendar`          | Deleting a default calendar                                                                                                                                |
| `ErrTooManyCalendars`         | Past 10 personal calendars, or 100 shared ones                                                                                                             |
| `ErrTooManyEvents`            | Past 50,000 events in a calendar                                                                                                                           |
| `ErrInvalidCalendar`          | Missing or too long name, a color other than `#rrggbb`, shared options on a personal one                                                                   |
| `ErrInvalidEvent`             | Title, texts, times or time zone                                                                                                                           |
| `ErrInvalidRecurrence`        | A rule that cannot be read, more often than hourly, or on an occurrence                                                                                    |
| `ErrInvalidOccurrence`        | No occurrence of the series at that start, or a scope other than `one` and `following`                                                                     |
| `ErrInvalidRange`             | An empty range, or longer than 366 days                                                                                                                    |
| `ErrInvalidAttendees`         | Attendees who are not active members, more than 100 with the people invited by email, or changed by someone else than the organizer or with one occurrence |
| `ErrTooManyBots`              | More than one bot that joins calls among the attendees                                                                                                     |
| `guests.ErrNoMailing`         | Inviting someone by email while mailing is off                                                                                                             |
| `guests.AddressesError`       | Inviting by email what is not an address; lists them                                                                                                       |
| `guests.MembersError`         | Inviting by email the address of an active member; lists them                                                                                              |
| `guests.LimitError`           | Inviting more people by email than a day allows                                                                                                            |
| `guests.ErrTooManyCallGuests` | Choosing more than 5 people invited by email for the call                                                                                                  |
| `ErrAllDayCall`               | An all-day event with a call                                                                                                                               |
| `ErrOccurrenceCall`           | Turning the call of one occurrence of a series on or off                                                                                                   |
| `ErrCallsDisabled`            | Giving an event a call while the workspace's chats are off                                                                                                 |
| `ErrNoEventCall`              | The call of an event without one, or cancelled                                                                                                             |
| `CallNotOpenError`            | Starting or joining a call before it opens; tells when it does (`OpensAt`)                                                                                 |
| `ErrCallOver`                 | Starting or joining a call that takes nobody any more                                                                                                      |
| `ErrNoSuchLink`               | An answer link that is unknown                                                                                                                             |
| `ErrLinkUnavailable`          | An answer link while the workspace is locked, or its calendars off                                                                                         |
| `ErrEventChanged`             | Answering by link an event changed since it was read                                                                                                       |
| `ErrNotAnswerable`            | Answering by link an event cancelled or over, or in a read-only workspace                                                                                  |
| `ErrNotInvited`               | Answering an event the actor is not invited to                                                                                                             |
| `ErrInvalidAnswer`            | An answer other than accepted, tentative and declined, or a comment longer than 500 characters                                                             |
| `ErrInvalidPeriod`            | A month or year that does not start on its first day, or another period                                                                                    |
| `ErrInvalidTimeZone`          | An unknown time zone in `Stats`                                                                                                                            |
| `ErrOverlap`                  | A busy event overlapping another one in a calendar refusing overlaps                                                                                       |
| `ErrNoSuchMember`             | A free slot search for a user who is not an active member                                                                                                  |
| `ErrInvalidDuration`          | A free slot length out of 5 to 1440 minutes, or not a multiple of 5                                                                                        |
| `ErrInvalidFrom`              | A free slot search starting more than 366 days away from now                                                                                               |

## Metrics

Declared in [metrics.go](metrics.go) (`bp_calendars_<category>_...`). Changes are counted once committed.

| Metric                         | Type      | Labels   | Description                                                                                                                                                  |
|--------------------------------|-----------|----------|--------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `events_created_total`         | counter   | `kind`   | Events created: `single`, or `series` (with a repeat rule)                                                                                                   |
| `events_updated_total`         | counter   | `scope`  | Events changed, by what the change applied to: `all` (the event or the whole series), `one` (an occurrence) or `following` (an occurrence and the next ones) |
| `events_deleted_total`         | counter   | `scope`  | Events deleted, by what the deletion applied to: `all`, `one` or `following`                                                                                 |
| `invitations_sent_total`       | counter   |          | Invitations sent: members and people invited by email, newly invited to an event, counted once committed                                                     |
| `invitations_answered_total`   | counter   | `answer` | Invitations answered: `accepted`, `declined` or `tentative`                                                                                                  |
| `feeds_fetches_total`          | counter   | `result` | Feed fetches by token: `served`, `not_found` (unknown token, or a feed no longer served) or `error`                                                          |
| `feeds_build_duration_seconds` | histogram |          | Time to build the iCalendar document of a feed                                                                                                               |

## Dependencies

| Interface           | Provider                                               | Use                                                                                                                                                                                                          |
|---------------------|--------------------------------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Broker`            | [`broker`](../broker/README.md)                        | Live events on `ChannelCalendars`                                                                                                                                                                            |
| `IntegrationEvents` | [`integrationevents`](../integrationevents/README.md)  | Events created or changed, and invitations, told to the workspace's integrations (`event.*`)                                                                                                                 |
| `WorkspaceSettings` | [`workspacesettings`](../workspacesettings/README.md)  | `calendars.enabled`, `calendars.sync`, `calendars.free_slot_minutes`                                                                                                                                         |
| `Projects`          | [`projects`](../projects/README.md)                    | Projects, milestones and tasks of project calendars; a member's projects (CalDAV)                                                                                                                            |
| `WorkHours`         | [`workhours`](../workhours/README.md)                  | Events refused outside working hours; the schedule free slots fit in                                                                                                                                         |
| `Workspaces`        | [`workspaces`](../workspaces/README.md)                | Who may be invited (`ActiveMembersIn`, `ActiveMembersByEmail`), the workspace in mails, who a feed is read as (`IsMember`, `IsAdmin`)                                                                        |
| `Users`             | [`users`](../users/README.md)                          | Attendees mailed, the organizer named, feeds' language and names, a member's time zone (free slots)                                                                                                          |
| `Mailing`           | [`mailing`](../mailing/README.md)                      | Invitation mails; whether people can be invited by email                                                                                                                                                     |
| `Notifications`     | [`notifications`](../notifications/README.md)          | Invitations to attendees, answers and guests waiting in calls to organizers; their email lines                                                                                                               |
| `Plans`             | [`plans`](../plans/README.md)                          | Why calendar sync is off: the workspace's plan does not include `calendars_sync` (`Entitlements`)                                                                                                            |
| `Guests`            | [`guests`](../guests/README.md)                        | Daily limits of the people invited by email and of the mails they get, and their access to calls                                                                                                             |
| `Chats`             | [`chats`](../chats/README.md#calls-of-calendar-events) | The calls of events; `LocateForBot` finds the events that the [actions](../chats/README.md#actions) of bots' messages open                                                                                   |
| `CallBots`          | [`integrations`](../integrations/README.md#bots)       | Which attendees are bots that join calls (its `Directory`)                                                                                                                                                   |
| `db.Handler`        | [`db`](../db/README.md)                                | `calendars`, `calendars_events`, `calendars_prefs`, `calendars_attendees`, `calendars_external_attendees`, `calendars_external_links`, `calendars_feeds`, `calendars_app_passwords`, `calendars_sync_states` |
| `cachestore.Storer` | [`cachestore`](../cachestore/README.md)                | Guests waiting in calls, not looked at again for 5 minutes                                                                                                                                                   |

## fx integration

```go
fx.New(
    calendars.Module,
    // ...
)
```
