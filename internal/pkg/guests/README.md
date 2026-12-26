# guests

The people members invite by email from outside their workspace. They have no account and take no seat: they are not users, and no route of the members accepts them.

- **Events:** anyone may be invited, whatever the switches below. The [calendars](../calendars/README.md#people-invited-by-email) keep them; this package holds what is common: addresses, sending limits and retention.
- **Pages, calls of public channels and calls of events:** guest access, with the invitations below.

## Switches

Guest access needs the three of them. `Availability` gives nil, or an `*UnavailableError` (it wraps `ErrUnavailable`) naming the first one off in `By`. Turning one off stops every invitation at once; they work again once it is back on, if they have not expired.

| Switch    | Where                                                                | Default                                               |
|-----------|----------------------------------------------------------------------|-------------------------------------------------------|
| Instance  | Instance setting `guests.enabled`                                    | off                                                   |
| Plan      | [Plan feature](../plans/README.md) `guests`                          | included for a workspace without a plan               |
| Workspace | [Workspace setting](../workspacesettings/README.md) `guests.enabled` | off; not available while one of the two others is off |

## Invitations

`InviteToPage` invites up to `MaxInvites` (20) addresses at once to a page the viewer manages, not in the trash (`documents.ErrTrashed`) nor a project's description (`documents.ErrNoSuchDocument`). Each gets a mail ([`mails.GuestPageInvitation`](../mailing/mails/guest_page.go)) in the inviter's language, with the link `/guest/page?locale=<locale>#t=<token>`. The token is 32 random bytes, of which only the SHA-256 is kept.

There is one invitation per address and page, call, or event with a call. Inviting someone again renews it: new link (the former ones stop working), expiry, inviter and right to approve.

| State      | When                                                                                                                               |
|------------|------------------------------------------------------------------------------------------------------------------------------------|
| `pending`  | They have not come in yet                                                                                                          |
| `accepted` | They came in                                                                                                                       |
| `expired`  | The workspace's `guests.invitation_days` went by since they were invited to a page; the call, or the last call of the event, ended |
| `revoked`  | Someone revoked it, or who invited left the workspace or no longer manages the page, or the event no longer lets them in its calls |

- **Who sees and revokes them:** who manages the page (`PageInvitations`, `RevokePageInvitation`), who started the call (`CallInvitations`, `RevokeCallInvitation`), and the workspace's admins for all of them (`Invitations`, `RevokeInvitation`).
- **Who invited leaves the workspace:** [`workspaces.RemoveMember`](../workspaces/README.md) revokes their invitations in its transaction.
- **Who invited no longer manages the page:** this can happen in many ways (their access, a group, a move of the page...), so it is checked whenever an invitation is read or used, and the invitation is then revoked for good. A no of the read replica is asked again to the primary first. Pages turned off in the workspace revoke nothing.

## Links and sessions

A guest is an address in a workspace (`guests`), known from its first invitation on, with the name they give when they come in. Coming in takes the link they received and a one-time code, mailed to the same address: a link forwarded, or found in a history, opens nothing.

1. `OpenLink` tells what a link opens. It checks, each time and on the primary, that the invitation is not revoked (`ErrInvitationRevoked`) nor expired (`ErrInvitationExpired`), that who sent it still manages the page, that the page is not in the trash nor the workspace locked (`ErrLinkUnavailable`), and the [switches](#switches) (`ErrUnavailable`). It records nothing: mail scanners open links.
2. `SendCode` mails a code ([`mails.GuestCode`](../mailing/mails/guest_code.go)), in the language of their browser. It replaces the former one.
3. `NewSession` takes the code and opens a session: another secret token, which their browser keeps. The session records where it was opened from (`Device`): the browser's user agent (256 bytes), the IP, and the country and region it is in ([`geoip`](../geoip/README.md)), as [members' sessions](../auth/README.md) do. No route gives them, and they go with the session.
4. `Authenticate` checks a link with a session, of the same guest. **Everything a guest opens goes through it, on each request**, so that revoking, or turning a switch off, takes effect at once.

A session is of the guest, not of the link: the code is asked once per browser for all their invitations in a workspace. `SetName` names them in all of the workspace; names with characters that do not show are refused (`ErrInvalidName`).

| Limit                 | Value                                                                                                                                              |
|-----------------------|----------------------------------------------------------------------------------------------------------------------------------------------------|
| Code                  | 6 digits, 10 minutes, used once                                                                                                                    |
| Tries of a code       | 5 (`InvalidCodeError` tells those left, then `ErrTooManyAttempts`), counted before the code is compared, so that tries made at once do not pass it |
| Codes sent to a guest | one a minute, 10 a day in UTC (`CodeTooSoonError` tells when to ask again)                                                                         |
| Session               | 90 days, as long as the longest invitation                                                                                                         |

Only hashes are kept (SHA-256). A code is hashed with the token of the link it was asked with, which is not kept: six digits alone would be found from their hash. So a code works only with that link.

## Reading a page

`Page`, `PageVersion` and `PageFile` read the page of a link, after `Authenticate`: always its latest saved version, not the changes of a co-editing in progress. What the page refers to in the workspace comes without its data, and comments are left out: [`documents.GuestPage`](../documents/README.md#guests) decides what shows. A file opens only if that version shows it (`ErrNoSuchFile`). While the workspace has its pages off, the link is unavailable (`ErrLinkUnavailable`).

`Page` also tells whether they may decide on this version now (`CanApprove`) and their decision on it. `ApprovePage` approves the version they read (`approved`), or asks for changes (`changes_requested`), with a note (1000 characters), required to ask for changes (`ErrNoteRequired`). Deciding again replaces the decision. They may when:

- their invitation says so, approvals are on in the workspace, which is not read-only, and the page's project is not archived (`ErrCannotApprove`);
- they gave their name (`ErrInvalidName`);
- this version is still the latest (`ErrPageChanged`).

The page's reviewers do not stop them. The decision outlives the invitation: see [`documents`](../documents/README.md#history-restore-and-approvals).

## Calls

Who started a call of a public channel invites people to it while it goes on (`InviteToCall`), `MaxCallGuests` (5) at once: nobody else does, and no other chat takes guests (topics neither). The link works until the call ends. The mail ([`mails.GuestCallInvitation`](../mailing/mails/guest_call.go)) and the guests are not told the channel's name.

- `Call` reads the call of a link: `waiting` until a member is in it, then `open`, with who is in it now, named. Members' addresses are never given.
- `JoinCall` lets a device in, once they gave their name (`ErrInvalidName`), a member is in (`chats.ErrNobodyInCall`) and there is room (`chats.ErrCallFull`). A read-only workspace takes none (`ErrCannotJoinCall`). Working hours do not apply to guests.
- The access lasts `chats.GuestCallAccessTTL` (10 min): the next one takes joining again, and so passing every check again.
- A guest is in a call with `chats.MaxGuestDevices` (3) devices at most.
- `CallConsents` tells which [bots](../chats/README.md#bots-in-calls) are in the call they are in, and `AnswerCallBot` whether they let one get their audio: they are asked as members are. Their answers are deleted with them.
- `LeaveCall` makes a device leave: the media server closes its connection, and its token opens the call no more.

Revoking an invitation takes the guest out of the call at once. What is lost otherwise (a switch turned off, the inviter gone, the workspace locked or read-only, the channel no longer public) is looked for every 30 seconds (`CheckCallsOnce`, on one server at a time), also for those who left while a token of theirs may still work. What happens in the call is in [`chats`](../chats/README.md#guests-in-calls).

### Calls of events

Who joins the calls of an event among the people it invites by email is the [calendars'](../calendars/README.md#who-joins-among-the-people-invited-by-email) to tell, at each change of the event and in its transaction: `SetEventGuests`. Those who are not given any more lose their invitation and leave the call; the others keep their link, whatever changed; the new ones get one, whose token is returned for the mail of the event. No link is made while guest access is off, or once the organizer left: turned on later, it gives them links at the next change of the event.

`LinkEventGuests` gives who may join now one more link (`guests_invitations_links`): each calendar file mailed replaces the event in their calendar app, and needs the link again, whose token is not kept. All of them work, until the invitation is over, revoked or renewed.

One link opens every call of the event, until 12 h after the end of its last occurrence (`NoEnd` for a series without one). The calendars tell which call it opens now (`EventCalls`, set with `SetEventCalls` since they depend on this package):

- before the next occurrence starts, `Call` is `early` with `OpensAt`, and `JoinCall` gives `CallNotOpenError`;
- then as above, without a `Call` while no member started it: guests do not start calls. While `Call` is `waiting`, once they gave their name and while the workspace takes calls, the calendars are told (`EventCalls.GuestWaiting`, with the occurrence `EventCall.Occurrence`): its organizer is [notified](../calendars/README.md#who-joins-among-the-people-invited-by-email), once per guest and occurrence. A failure is logged, and the guest reads the call all the same;
- past the last one, `ErrCallEnded`.

An admin revoking such an invitation also takes the choice back on the event (`can_join_call`), so that its next change does not invite them again; the others keep theirs.

## Addresses

`CleanAddresses` reads addresses: trimmed, in lower case, each once (`AddressesError` names the malformed ones). The address of an active member of the workspace is refused, named (`MembersError`); an account elsewhere on the instance is not told.

## Sending limits

`CountInvitations` counts the people a member invites by email today (UTC), in the transaction of the invitation, and refuses (`LimitError`) to pass the member's limit, or their workspace's (`Workspace` true). There is one count for everything people are invited to. Invitations of a workspace are counted one at a time (an advisory lock), so that two at once do not pass a limit together. An invitation rolled back is not counted.

Only invitations count, sent again included: not the mails telling a change or a cancellation of an event. For nobody to be flooded by an event changed again and again, `CountMails` holds these, for an address in a workspace, past `MaxChangeMails` (50) a day (UTC), and `MaxCancellationMails` (100) for cancellations: the change is made, and the person is not told.

## Known limits

- Who holds a forwarded link, without reading the mailbox, may ask for codes and use their tries up: nothing opens, but the guest gets no other code that day. Sessions already open go on.
- Whether who invited still manages the page is read from the read replica: their loss of access takes effect once it caught up. Leaving the workspace and revoking do not depend on it.
- `event.call_*` live events reach every member of the workspace, as those of events do, with identifiers only: they tell a private event has a call going on.

## Retention

An hourly job (`CleanupOnce`, on one server at a time) deletes, `guests.retention_days` after they are over:

- the invitations to pages and calls, once expired or revoked, then the guests no invitation names any more, with their name, sessions and presence in calls;
- the people invited to events, with their answers, their links and the notifications naming them (their answers, and that they waited in a call), once the event is over (its last occurrence), deleted, or their invitation withdrawn.

Deleting a member's data ([erasures](../erasures/README.md)) revokes the invitations they sent and keeps them without their sender.

## Settings

Instance settings, category `guests`:

| Key                                | Type   | Default | Description                                                                       |
|------------------------------------|--------|---------|-----------------------------------------------------------------------------------|
| `guests.enabled`                   | bool   | false   | Lets workspaces turn guest access on                                              |
| `guests.retention_days`            | uint16 | 90      | Days the data of external people is kept once over (1 to 3650)                    |
| `guests.invitations_per_member`    | uint32 | 100     | People a member may invite by email in a day (1 to 100000)                        |
| `guests.invitations_per_workspace` | uint32 | 500     | People the members of a workspace may invite in a day, all together (1 to 100000) |

Workspace settings, category `guests`:

| Key                      | Type | Default | Description                                  |
|--------------------------|------|---------|----------------------------------------------|
| `guests.enabled`         | bool | false   | Guest access in the workspace                |
| `guests.invitation_days` | int  | 7       | Days an invitation to a page works (1 to 90) |

## Metrics

Declared in [metrics.go](metrics.go) (`bp_guests_invitations_...`).

| Metric                | Type    | Labels   | Description                                                                                      |
|-----------------------|---------|----------|--------------------------------------------------------------------------------------------------|
| `sent_total`          | counter |          | Invitations to pages and calls sent, again included                                              |
| `revoked_total`       | counter | `reason` | Invitations revoked: `member` (someone did) or `access` (who invited no longer manages the page) |
| `cleaned_total`       | counter | `kind`   | Rows deleted after the retention: `invitations` `guests` or `attendees` (of events)              |
| `held_total`          | counter |          | Mails of changes of events held, their address having got too many that day                      |
| `approvals_total`     | counter |          | Page versions approved by guests, again included                                                 |
| `codes_sent_total`    | counter |          | One-time codes mailed                                                                            |
| `codes_checked_total` | counter | `result` | Codes given: `valid`, `invalid`, `expired` or `too_many`                                         |

## Dependencies

| Interface           | Provider                                              | Use                                                                                                                                                                                     |
|---------------------|-------------------------------------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Chats`             | [`chats`](../chats/README.md)                         | Calls guests join, and are taken out of                                                                                                                                                 |
| `Documents`         | [`documents`](../documents/README.md)                 | Who manages a page; pages read by guests                                                                                                                                                |
| `EventCalls`        | [`calendars`](../calendars/README.md#calls-of-events) | Where the calls of an event stand for its guests; set by the calendars with `SetEventCalls`                                                                                             |
| `Files`             | [`files`](../files/README.md)                         | Files of the pages read                                                                                                                                                                 |
| `GeoIP`             | [`geoip`](../geoip/README.md)                         | Country and region of a session's IP                                                                                                                                                    |
| `Mailing`           | [`mailing`](../mailing/README.md)                     | Invitation and code mails                                                                                                                                                               |
| `Plans`             | [`plans`](../plans/README.md)                         | Whether the plan includes `guests`                                                                                                                                                      |
| `Settings`          | [`settings`](../settings/README.md)                   | The instance switch, the limits and the retention                                                                                                                                       |
| `Users`             | [`users`](../users/README.md)                         | Name and language of who invites                                                                                                                                                        |
| `WorkHours`         | [`workhours`](../workhours/README.md)                 | Time zone of the workspace, else of who invites, named in the invitation mails to pages                                                                                                 |
| `Workspaces`        | [`workspaces`](../workspaces/README.md)               | Members and admins                                                                                                                                                                      |
| `WorkspaceSettings` | [`workspacesettings`](../workspacesettings/README.md) | The workspace switch, the days an invitation works, nicknames                                                                                                                           |
| `db.Handler`        | [`db`](../db/README.md)                               | `guests`, `guests_invitations`, `guests_invitations_links`, `guests_invitations_sent`, `guests_mails_sent`, `guests_codes`, `guests_sessions`, the guests in calls; the retention of `calendars_external_attendees` |
