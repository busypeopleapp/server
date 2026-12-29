# workspaces

Workspace management.

## Overview

The `workspaces` package provides the `Handler` interface for workspace operations and the `Workspace` interface representing a single workspace instance. It handles slug generation, membership checks, URL/link construction using application settings, and the deletion of workspaces (see [Deletion](#deletion)).

## Handler

`Handler` is the top-level interface implemented by `Instance`:

| Method                        | Description                                                                                                                                                                                                                                                                                                                                                                                                                                |
|-------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `AddMember`                   | Add a user to a workspace (as member or admin) with their workspace names, or bring a removed member back; `ErrAlreadyMember` for an active member, `ErrEmailDomainNotAllowed` for a person whose email is outside the workspace\'s allowed email domains (bots are not checked)                                                                                                                                                           |
| `AdminURL`                    | The address of the instance admin UI, `<scheme>://admin.<domain>`                                                                                                                                                                                                                                                                                                                                                                          |
| `BuildLink`                   | Build an absolute URL from a relative link in a workspace, or in the instance admin UI without one                                                                                                                                                                                                                                                                                                                                         |
| `Count`                       | Return the number of workspaces in use (deleted ones left out)                                                                                                                                                                                                                                                                                                                                                                             |
| `Delete`                      | Delete a workspace: hidden at once from everyone but instance admins' `List`, purged later; publishes `WorkspaceDeleted`, writes an admin log entry, drops the caches. Already deleted: no-op; unknown: `ErrNoSuchWorkspace`                                                                                                                                                                                                               |
| `Create`                      | Create a workspace, publish `WorkspaceCreated` and write an admin log entry                                                                                                                                                                                                                                                                                                                                                                |
| `Domain`                      | The instance's domain, the `CommonAppDomain` setting                                                                                                                                                                                                                                                                                                                                                                                       |
| `CheckSlug`                   | Tell whether a new workspace could take a slug: nil, `ErrInvalidSlug`, `ErrReservedSlug` or `ErrUsedSlug` (a deleted workspace keeps its slug until its purge); it does not hold it                                                                                                                                                                                                                                                        |
| `GenerateSlug`                | Generate a free slug from a workspace name                                                                                                                                                                                                                                                                                                                                                                                                 |
| `Get`                         | Retrieve a workspace by ID (cached, 10 min TTL)                                                                                                                                                                                                                                                                                                                                                                                            |
| `GetByExternalID`             | Retrieve the workspace a SaaS manages under an external id, deleted or not (not cached); `ErrNoSuchWorkspace` when there is none                                                                                                                                                                                                                                                                                                           |
| `GetBySlug`                   | Retrieve a workspace by slug (cached, 10 min TTL)                                                                                                                                                                                                                                                                                                                                                                                          |
| `GetMember`                   | Read-model for a single workspace member (identity, names, admin flag, joined-on, `HasPassword`), removed ones included (`Removed`)                                                                                                                                                                                                                                                                                                        |
| `GetMembers`                  | Batch read-model for a list of user ids, removed members included; unknown / never-member ids silently skipped                                                                                                                                                                                                                                                                                                                             |
| `GetUserWorkspaceMemberships` | Return workspace memberships for a user                                                                                                                                                                                                                                                                                                                                                                                                    |
| `GetUserWorkspaces`           | Return the workspaces a user is an active member of                                                                                                                                                                                                                                                                                                                                                                                        |
| `IsManaged`                   | Whether a SaaS manages a workspace (it has an external id), deleted or not; `ErrNoSuchWorkspace` when unknown or purged                                                                                                                                                                                                                                                                                                                    |
| `IsAdmin`                     | Check if a user is an active admin of a workspace                                                                                                                                                                                                                                                                                                                                                                                          |
| `IsMember`                    | Check if a user is an active member of a workspace                                                                                                                                                                                                                                                                                                                                                                                         |
| `ActiveMembersByEmail`        | Which of some addresses (lower case) are those of active members, with their ids; the address of an account elsewhere is left out like an unknown one                                                                                                                                                                                                                                                                                      |
| `List`                        | List workspaces with optional name/slug filters and pagination, deleted ones included (`DeletedAt`) unless `Deleted` says deleted only (true) or in use only (false); in use first, then deleted, each by slug: for instance admins                                                                                                                                                                                                        |
| `PurgeBefore`                 | When a workspace must have been deleted to be due for the purge (`SettingsPurgeDays` before the time given)                                                                                                                                                                                                                                                                                                                                |
| `Restore`                     | Bring back a deleted workspace not yet due for the purge (`ErrRestoreTooLate` otherwise); publishes `WorkspaceUpdated`, writes an admin log entry (an update). In use: no-op; unknown or purged: `ErrNoSuchWorkspace`                                                                                                                                                                                                                      |
| `RemoveMember`                | Remove a user from a workspace, softly (idempotent)                                                                                                                                                                                                                                                                                                                                                                                        |
| `MemberPicturesUsed`          | Whether members have profile pictures in a workspace (`workspace.member_pictures`)                                                                                                                                                                                                                                                                                                                                                         |
| `RemoveMemberPicture`         | Clear an active member's picture, publishing `WorkspaceMemberUpdated`; returns the picture removed (nil without one, nothing published then)                                                                                                                                                                                                                                                                                               |
| `SetMemberPicture`            | Make a stored picture an active member's, with its color, publishing `WorkspaceMemberUpdated`; returns the picture replaced. `ErrPicturesDisabled` when the workspace does not use them                                                                                                                                                                                                                                                    |
| `MarkInvited`                 | Record an invitation sent to a member now; `*InvitationTooSoonError` within `InvitationInterval` (1 hour) of the last one                                                                                                                                                                                                                                                                                                                  |
| `UpdateMember`                | Change an active member's workspace names (nil leaves a name, "" clears it, not the first and last names) and position (nil leaves it, "" clears it), in one transaction; publishes `WorkspaceMemberUpdated`                                                                                                                                                                                                                               |
| `SearchMembers`               | Paginated search of active workspace members with optional name/email/admin filters, sorted by `Order` (`name`, `joined`, `admins_first`); the text is split on whitespace into words, each found, case- and accent-insensitive, anywhere inside the first name, last name, email, nickname or position (from 3 characters); without an explicit order, members where a word starts a field, or a word within it, come first, then by name |
| `Team`                        | A member's team: their groups and projects not archived, by name, each with its active members count and up to `MaxTeamMembers` (100) members by name, and the distinct `People` of both but the member, those sharing the most first, then by name, at most `MaxTeamPeople` (20); its queries run in parallel, members read at once                                                                                                       |
| `SetOwner`                    | Name the owner a SaaS invited for a workspace (an invalid id: none) and drop its caches                                                                                                                                                                                                                                                                                                                                                    |
| `SetAdmin`                    | Set or remove the admin flag for a workspace member                                                                                                                                                                                                                                                                                                                                                                                        |
| `Update`                      | Update a workspace, publish `WorkspaceUpdated` (and `WorkspacePlanChanged` when another plan, or none, is assigned, `WorkspaceStateChanged` when the state is set), write an admin log entry, invalidate cache                                                                                                                                                                                                                             |
| `DeletePlan`                  | Delete a plan, taking it off the workspaces that have it (deleted ones not purged yet included) as `Update` with `RemovePlan` does, in one transaction                                                                                                                                                                                                                                                                                     |
| `AssignDefaultStorage`        | Give the default storage to the workspaces waiting for one, in the caller's transaction, publishing `WorkspaceUpdated` and writing an admin log entry for each; returns what drops their caches once committed (see [Storage assignment](#storage-assignment))                                                                                                                                                                             |
| `MembersCount`                | Active members of a workspace, as the users quota of its plan counts them                                                                                                                                                                                                                                                                                                                                                                  |
| `ExcludedMembersCount`        | Active members of a workspace (bots left out) whose email is outside a list of allowed email domains; none excludes nobody                                                                                                                                                                                                                                                                                                                 |

## Workspace

`Workspace` represents a single workspace and is returned by `Get`, `GetBySlug`, `Create`, `Update`, `Restore` and `List`:

| Method           | Description                                                                                               |
|------------------|-----------------------------------------------------------------------------------------------------------|
| `BuildLink`      | Build an absolute URL from a relative link                                                                |
| `ExternalID`     | Identifier the SaaS manages it under (nil for a local workspace, see [SaaS management](#saas-management)) |
| `DeletedAt`      | When the workspace was deleted, nil while in use (only `List` returns deleted ones)                       |
| `Description`    | Workspace description (empty string if unset)                                                             |
| `GetMemberInfos` | Get membership details (cached, 10 min TTL)                                                               |
| `ID`             | Workspace identifier                                                                                      |
| `IsAdmin`        | Check if a user is an active admin                                                                        |
| `IsMember`       | Check if a user is an active member                                                                       |
| `Name`           | Workspace name                                                                                            |
| `Owner`          | The owner the SaaS invited (null for a local workspace, or once their account is deleted)                 |
| `NullID`         | Workspace identifier as `types.NullIDV7`                                                                  |
| `Plan`           | Plan ID assigned to the workspace (null if none)                                                          |
| `Slug`           | Workspace slug                                                                                            |
| `State`          | What its members may still do: `active`, `read_only` or `locked` (see [States](#states))                  |
| `Storage`        | Storage ID assigned to the workspace (null if none); set at creation, immutable                           |
| `Update`         | Update the workspace and refresh the instance in place                                                    |
| `URL`            | Full workspace URL (`<scheme>://<slug>.<domain>`)                                                         |

## Storage assignment

A workspace stores user-uploaded content on a configured storage backend (see [`storage`](../storage/README.md)). Once set, the assignment is **sticky for life** — only a separate, out-of-scope migration tool can move a workspace between storages.

### Create

- `CreateParams.Storage` set explicitly → that storage is used (FK-validated; an unknown id returns `ErrInvalidStorage`).
- `CreateParams.Storage` empty → the SQL layer falls back to whichever storage has `is_default = TRUE`.
- `CreateParams.NoStorage` → no storage on purpose (`workspaces.no_storage`), even with a default one; it wins over `Storage`.
- Empty + no default configured → the workspace is created with no storage (`Storage()` returns an invalid `NullIDV7`) and waits for one: `AssignDefaultStorage`, called by [`storage`](../storage/README.md) when the first storage is created or a default is set, gives it that storage, but leaves those of `NoStorage` as they are.

A workspace without a storage takes no file ([`files`](../files/README.md) answers `ErrNoStorage`). Only the [exports](../exports/README.md) of its members' data go to the default storage.

### Update — late assignment, never reassignment

`UpdateParams.Storage` allows exactly one transition: `NULL` → an id, on a workspace that currently has no storage. This covers the workspaces created with `NoStorage`, and those still waiting for a storage.

- Workspace currently has no storage + valid storage id → assignment succeeds.
- Workspace currently has a storage → `ErrStorageAlreadySet` (the API rejects any attempt to change it).
- Storage id does not exist → `ErrInvalidStorage`.
- `UpdateParams.Storage` zero / `Valid:false` → no-op for the storage column.

The guard is enforced in SQL via `SetWorkspaceStorage WHERE id = $1 AND storage IS NULL`, so a concurrent writer that wins the race is reported the same way as a non-racy already-set attempt.

## Slug rules

Workspace slugs follow the shared rules of [`slugs`](../../../pkg/slugs/README.md):

- lowercase letters and digits in words joined by single hyphens, at most 128 characters; checked on `Create` and `Update` (`ErrInvalidSlug`)
- unique across workspaces (`workspaces_slug_index`); a collision on `Create` or `Update` is `ErrUsedSlug`
- never one of `ReservedSlugs` (`admin`, the host of the instance admin UI, `api` and `www`): `ErrReservedSlug`, and the `workspaces_slug_not_reserved` constraint
- `GenerateSlug` builds the slug from the name (`workspace` when the name yields nothing) and takes the first free `-N` variant, found with one `SelectWorkspaceSlugsLike` query (a reserved slug counts as taken: `Admin` gives `admin-2`)

## Link building

`BuildLink` constructs absolute URLs using the `CommonAppDomain` and `CommonInsecureMode` settings:

- With a workspace: `<scheme>://<slug>.<domain><path>`
- Without a workspace (null ID): `<scheme>://admin.<domain><path>`, the instance admin UI (`AdminURL` gives its address)

No link points to the bare domain: it only redirects visitors elsewhere, and serves a few files shared by every subdomain.

## Caching

All lookups use `cachestore.Once` with a 10-minute TTL. Cache keys:

| Operation        | Key format                                        |
|------------------|---------------------------------------------------|
| `Get`            | `workspace:id:<id>`                               |
| `GetBySlug`      | `workspace:slug:<slug>`                           |
| `GetMemberInfos` | `workspace_member_infos:<user_id>:<workspace_id>` |

`Update`, `Delete` and `Restore` invalidate both the ID and slug cache keys after a successful write.

## Member names

Every member has workspace names in `users_names`, written in the transaction that adds them: `AddMember` requires a first and a last name (`MemberNames.FirstName` / `LastName`, trimmed, at most `MaxMemberNameLength = 128` characters); the title (civility, at most 8), middle name (128) and nickname (64) are optional. `UpdateMember` changes them: a nil field is left, an empty one cleared, but the first and last names cannot be cleared. A civility or a nickname cannot be set while the workspace's `workspace.civility` or `workspace.nicknames` setting is off (`CheckNamesUsed`, a `*MemberNameError` with `Disabled`, before any write); clearing them is allowed, and the ones set stay. Invalid names return a `*MemberNameError` (wrapping `ErrInvalidMemberName`) naming the field, and its `Max` when too long, before any DB write. After the write, the `user:user_names:<user>:<workspace>` cache entry is invalidated.

## Member position

A member has a position in each workspace (`users_workspaces.position`, "Designer"), returned with them as `Position` (nil without one). `AddMember` sets it when given (`AddMemberParams.Position`), `UpdateMember` sets or clears it. It is trimmed and its whitespace runs, line breaks included, become one space; at most `MaxMemberPositionLength` (100) characters, else a `*MemberNameError` on `position`. A check keeps it on one line, trimmed and never empty in the table.

A change of names, position or picture publishes `WorkspaceMemberUpdated` (chat channel, routed by workspace) with the member's names, position and picture after it; [realtime](../realtime/README.md#member-updates) sends it to the workspace's sockets.

## Member pictures

A member has a profile picture in each workspace (`users_workspaces.picture`, a file of [files](../files/README.md#profile-pictures), and `picture_color`, its dominant color), returned with them as `Picture` (`File`, `Color`; nil without one). Deleting the file clears both. `SetMemberPicture` and `RemoveMemberPicture` change it, in the caller's transaction when given one, and return the picture they replace for the caller to delete: [memberpictures](../memberpictures/README.md) runs the whole change. While the workspace's `workspace.member_pictures` setting is off, `SetMemberPicture` refuses (`ErrPicturesDisabled`), and `GetMember`, `GetMembers` (so `Team`) and `SearchMembers` give no `Picture`; removing still works, and the pictures set stay.

A picture change publishes `WorkspaceMemberUpdated` like a change of names or position, with the picture.

## Bots

An [integration's bot](../integrations/README.md#bots) joins a workspace through `AddBot` (its name as its first name), not `AddMember`: it publishes `WorkspaceAddedBot` instead of `WorkspaceAddedMember`, so it joins no channel and gets no welcome mail, but the [direct chats](../chats/README.md) of a bot brought back open again. It counts in no members quota (`CountActiveWorkspaceMembers` counts people only). `RenameBot` follows its manifest's name. `WorkspaceMember.Bot` tells a bot; `SearchMembersParams.Kind` keeps people (`KindPerson`) or bots (`KindBot`) only, and a bot's text search matches its handle instead of its email. Its integration removes it with `RemoveMember`.

## Soft removal

`RemoveMember` does not delete the membership: the `users_workspaces` row turns inactive and loses admin rights. The member's workspace names stay, and so do their project and chat memberships (the project and chat member lists leave them out while the member is removed). Every access check reads the `active` flag, their invitations of [guests](../guests/README.md#invitations) are revoked in the same transaction, and `WorkspaceRemovedMember` makes realtime close the member's connections and chats close their direct chats. `AddMember` brings a removed member back (`added_on` is reset, the admin flag is the one asked), restoring all of it. Their content stays attributed to them throughout; `GetMember` / `GetMembers` still return them with `Removed` set, so clients can show them as a deleted user. A member whose data is [erased](../erasures/README.md) leaves for good instead: the erasure closes the membership with `RemoveMember`, then deletes it with their names and the rest.

## Deletion

A workspace is deleted in two steps. `Delete` sets `workspaces.deleted_at`: from then on the workspace is not found by `Get` and `GetBySlug` (so `IsMember`, `IsAdmin` and every check built on them refuse it: REST, MCP, CalDAV, calendar feeds, OAuth), nor listed by `GetUserWorkspaces` and `GetUserWorkspaceMemberships`, and `Update` returns `ErrNoSuchWorkspace`. `WorkspaceDeleted` makes realtime close the live connections of its members, which reconnect without it. Its slug stays taken. Only instance admins see it, flagged by `DeletedAt` in `List`. Nothing else changes: its data, files and memberships stay as they were.

`Restore` brings it back as it was, as long as it was deleted less than the instance setting `workspaces.purge_days` ago (`SettingsPurgeDays`, category `workspaces`, 1 to 3650 days, 30 by default). Past it, the workspace is due for the purge and `Restore` refuses (`ErrRestoreTooLate`): the purge may be deleting its files, and the SQL guard (`RestoreWorkspace` only matches a workspace deleted since the cutoff) closes the race with it.

The purge itself is the [workspacepurge](../workspacepurge/README.md) module: it deletes the files of the workspaces due, then their row, which takes everything else with it (every foreign key to `workspaces` cascades). The accounts of the members stay, whether they belong to other workspaces or not.

## States

A workspace's `state` (the `workspace_state` enum) says what its members may still do:

| State       | Members may                                                                                     |
|-------------|-------------------------------------------------------------------------------------------------|
| `active`    | Do everything (the default)                                                                     |
| `read_only` | Read and export, and keep their own reading state (marking read, opening); nothing else changes |
| `locked`    | Only leave with their data (deleting their own data, once it exists)                            |

Instance admins set it with `UpdateParams.State` (an unknown one is `ErrInvalidState`, before any write). `Update` then also publishes `WorkspaceStateChanged` (chat channel, routed by workspace), which [realtime](../realtime/README.md#workspace-state) sends to the workspace's sockets as a `workspace.state` frame, so clients switch at once.

The state is enforced at the entry points, not by this package nor the other domain packages: background jobs (reminders, digests, the purge) still run. The REST workspace middleware ([`ValidWorkspace`](../rest/middlewares/workspace/README.md#workspace-states)) refuses the routes a state does not allow, [mcp](../mcp/README.md) refuses a locked workspace and the writing tools in a read-only one, [calendars](../calendars/README.md) serves no CalDAV nor feed of a locked workspace, and [oauth](../oauth/README.md) issues no token for one. Calls cannot start nor be joined, as those are REST writes; calls already running go on until left. Instance admin routes (`/workspaces/{id}`, ...) are not workspace-scoped and keep working.

## SaaS management

A workspace the [saas](../saas/README.md) package creates carries the identifier the SaaS manages it under (`workspaces.external_id`, unique, set with `CreateParams.ExternalID`) and the account of the owner it invited (`workspaces.owner`, set to null when that account is deleted). Instance admins cannot change, delete nor restore such a workspace: the REST resource refuses it with `403 SaaSManaged` after `IsManaged`. Local workspaces have neither.

## Invitations

`AddMemberParams.Invited` and `MarkInvited` record in `users_workspaces.invited_at` when a member was last sent an invitation to choose a password, so the REST layer can resend one at most once per `InvitationInterval`.

## Errors

| Error                      | Description                                                                                                                             |
|----------------------------|-----------------------------------------------------------------------------------------------------------------------------------------|
| `ErrNoSuchWorkspace`       | Workspace does not exist, or is deleted (see [Deletion](#deletion))                                                                     |
| `ErrRestoreTooLate`        | `Restore` of a workspace deleted longer ago than the purge delay                                                                        |
| `ErrInvalidSlug`           | Slug format is invalid                                                                                                                  |
| `ErrReservedSlug`          | Slug is one of `ReservedSlugs`; an `ErrInvalidSlug` too                                                                                 |
| `ErrUsedSlug`              | Slug is already taken                                                                                                                   |
| `ErrUsedExternalID`        | `CreateParams.ExternalID` is already another workspace's (it was created at the same time)                                              |
| `ErrInvalidStorage`        | `CreateParams.Storage` / `UpdateParams.Storage` references a storage that does not exist (FK violation)                                 |
| `ErrStorageAlreadySet`     | `UpdateParams.Storage` was set on a workspace that already has a storage assignment                                                     |
| `ErrInvalidState`          | `UpdateParams.State` is not `active`, `read_only` nor `locked`                                                                          |
| `ErrInvalidLocale`         | `CreateParams.Locale` / `UpdateParams.Locale` is not a supported locale                                                                 |
| `ErrInvalidMemberName`     | A member name is missing, blank, or too long (a `*MemberNameError` naming the field)                                                    |
| `ErrAlreadyMember`         | `AddMember` on an active member                                                                                                         |
| `ErrEmailDomainNotAllowed` | `AddMember` of a person whose email is outside the workspace's [allowed email domains](../workspacesettings/README.md#sign-in-settings) |
| `ErrNotMember`             | The user is not an active member (`GetMember`: never was one)                                                                           |
| `ErrPicturesDisabled`      | `SetMemberPicture` in a workspace that does not use profile pictures                                                                    |
| `ErrInvitationTooSoon`     | `MarkInvited` within an hour of the last invitation (an `*InvitationTooSoonError` with `Next`)                                          |

## Transactional writes

`Create`, `Update`, `Delete` and `Restore` run the SQL write, the broker `Publish` (outbox insert)
and the audit log insert inside a single transaction. If the caller passes a
`pgx.Tx`, it is reused (the caller owns commit); otherwise a new transaction
is begun and committed by the method. A failure at any step rolls everything
back. `CreateParams.Admin` and `UpdateParams.Admin` set the acting admin on
the audit log; `nil` records a system-initiated event.

`CreateParams.Locale` and `UpdateParams.Locale` set the workspace's default
language, its `workspace.default_locale`
[setting](../workspacesettings/README.md), in the same transaction, with the
audit log entry its admins' own change has. Empty, the setting is left as it is.

## Metrics

Declared in [metrics.go](metrics.go) (`bp_workspaces_<category>_...`). The gauges are read from the database once a second at most, and are the same on every instance: read them with `max()`.

| Metric                  | Type      | Labels | Description                                                                                                          |
|-------------------------|-----------|--------|----------------------------------------------------------------------------------------------------------------------|
| `members_added_total`   | counter   |        | Members added to workspaces; counted before the commit of a transaction the caller gives, so a rollback still counts |
| `members_removed_total` | counter   |        | Members removed from workspaces; counted like `members_added_total`                                                  |
| `members_active`        | gaugefunc |        | Active memberships, all workspaces in use together                                                                   |
| `workspaces_count`      | gaugefunc |        | Workspaces of the instance in use (deleted ones left out)                                                            |

## Dependencies

| Dependency                                            | Description                                                                                                                                                                                      |
|-------------------------------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| [`adminlogs.Handler`](../adminlogs/README.md)         | Audit log on `Create` / `Update` / `Delete` / `Restore`                                                                                                                                          |
| [`broker.Handler`](../broker/README.md)               | `WorkspaceCreated` / `WorkspaceUpdated` / `WorkspaceDeleted` / `WorkspacePlanChanged` outbox                                                                                                     |
| [`cachestore.Storer`](../cachestore/README.md)        | Redis cache layer                                                                                                                                                                                |
| [`db.Handler`](../db/README.md)                       | Database access (read/write split)                                                                                                                                                               |
| [`settings.Handler`](../settings/README.md)           | Application settings, the purge delay included                                                                                                                                                   |
| [`WorkspaceSettings`](../workspacesettings/README.md) | Which member names (`DisabledNameField`) and pictures (`MemberPicturesUsed`) a workspace uses, and which email domains it allows (`EmailDomains`); sets its default language (`SetTx`, `Forget`) |
| `*zap.Logger`                                         | Structured logger                                                                                                                                                                                |
