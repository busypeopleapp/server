# chats

Direct chats, groups, channels and topics of a workspace: their members, messages and change log.

The workspace setting `chats.enabled` (on by default) turns chats on. It needs the [plan](../plans/README.md) feature `chats` (`PlanFeature`): a workspace whose plan leaves it out reads the setting as off. Off, `RequireEnabled` returns `ErrDisabled`: every chat REST route answers 403 (the resource wraps each handler), and so do the checks other modules call (`CheckWatch`, `CheckUpload`, `CheckFileAccess`, `CheckBackgroundUpload`, `CheckBackgroundFileAccess`); email digests wait. Nothing is deleted: chats come back when it is turned on again.

## Kinds and visibility

| Kind      | Members                                                 | Created by           | Roles                              | Name                                              | Visibility                      |
|-----------|---------------------------------------------------------|----------------------|------------------------------------|---------------------------------------------------|---------------------------------|
| `direct`  | exactly 2, one chat per pair and workspace              | any workspace member | none                               | none                                              | `private`; `closed` with a bot  |
| `group`   | 3 to `chats.group.max_members` (workspace setting)      | any workspace member | none                               | optional                                          | `private`                       |
| `channel` | open                                                    | workspace admins     | `admin`, `member`                  | required, unique per workspace (case-insensitive) | `public`, `closed` or `private` |
| `topic`   | the people involved in its task (see [Topics](#topics)) | on demand            | `admin` (project admins), `member` | synced                                            | `closed`                        |

`private` chats are end-to-end encrypted (see [Private chats](#private-chats)): direct chats and groups always (except a direct chat with a bot, see below), channels when created so. `public` and `closed` can be swapped; nothing changes to or from `private`. States: `open`, `closed` (read-only) and `archived` (read-only, hidden from `ListMine` by default).

A direct chat becomes `closed` when one of its pair leaves the workspace, and opens again when they come back while the other is still there: `OnWorkspaceMemberChanged` follows `WorkspaceRemovedMember` and `WorkspaceAddedMember` (handler `chats_workspace_members`, normal channel) with a `chat.updated` change. So do the direct chats of an integration's bot, when its integration is removed and added again: `OnWorkspaceBotAdded` follows `WorkspaceAddedBot`, without putting the bot in the default channel. These events may be handled late, twice or out of order, so the membership decides: it is read and locked first, and an event it no longer agrees with changes nothing. Direct chats never change state otherwise.

A direct chat names who it is with: `Peer`, the member who is not the reader, set by `Get` and `ListMine` (the list in the same query) and kept after the other left the workspace, since memberships stay. A workspace admin reading a direct chat they are not in gets both members in `Members` instead. Other kinds have neither. A direct chat with oneself (notes to self, `OpenDirect` with one's own id) has one member, whose `Peer` is the reader.

A task topic carries its task (`SubjectType` `task`, `SubjectID`) and the task's number (`SubjectNumber`, set at creation since task numbers never change), for links to the task.

## Default channel

Every workspace has one default channel (`IsDefault`, at most one a workspace): a public channel named "General" in the workspace's [default language](../workspacesettings/README.md) when it is created ("Général" in French; renamable), with every member of the workspace in it.

- **Created** with the workspace (`EnsureDefaultChannel`, on `WorkspaceCreated`), its active members added, who get `chat.created`; the migration `add_chats_default_channel` gave one to existing workspaces (a public or closed channel already named "general" became it; beside a private one, it is "General (default)").
- **Members:** joining the workspace puts a member in it (`OnWorkspaceMemberChanged`, `member.joined`), read up to now; leaving the workspace leaves their membership dormant, as in every chat.
- **Refused** (`ErrDefaultChannel`, `409` over REST): leaving it, removing or banning a member, hiding it, archiving or deleting it, making it closed or private. Renaming it, its description, muting it and notifications work as for any channel.
- **First:** `ListMine` and the channel directory list it first.
- **Mentions:** in a workspace of more than [`MaxOpenDefaultMentions`](default_channel.go) (1000) members, `@channel` and `@here` there are for workspace admins only: others' notify no one (plain text).

## Permissions

`Actor` carries the user, whether they administer the workspace and whether they are an integration's bot (never in a private chat, see [Private chats](#private-chats)); the REST layer fills it.

| Action                                                                                                       | Who                                                                                                                                            |
|--------------------------------------------------------------------------------------------------------------|------------------------------------------------------------------------------------------------------------------------------------------------|
| See a chat (`Get`, `ListMembers`: members removed from the workspace are left out, their membership dormant) | its members, anyone for a public channel, workspace admins; otherwise `ErrNoSuchChat`                                                          |
| `CreateChannel`                                                                                              | workspace admins; the creator becomes its admin                                                                                                |
| `CreateGroup`, `OpenDirect`                                                                                  | any workspace member                                                                                                                           |
| `Update` a channel, `Delete` it, `SetRole`, `RemoveMember`, `Ban`, `Unban`, `ListBans`                       | channel admins and workspace admins                                                                                                            |
| `Update` a group                                                                                             | any member renames it; workspace admins archive it                                                                                             |
| `Delete` a group, `RemoveMember` from it                                                                     | workspace admins                                                                                                                               |
| `AddMembers`                                                                                                 | channel admins, workspace admins, members of a public channel or of one with `members_can_invite`; any member of a group, up to its size limit |
| `Join`                                                                                                       | anyone, to a public channel they are not banned from; workspace admins, to closed channels and groups                                          |
| `Leave`                                                                                                      | any member; the last admin of a channel with other members first names another (`ErrLastAdmin`)                                                |
| `Messages`, `Thread`, `Pins`, `Events`, `OngoingCall`, `Calls`, attached files                               | readers (see below)                                                                                                                            |
| `Send`                                                                                                       | members only, also for public channels and workspace admins (`ErrNotMember`)                                                                   |
| `EditMessage`                                                                                                | the author, while a member                                                                                                                     |
| `DeleteMessage`                                                                                              | the author while a member; channel admins and workspace admins (any message)                                                                   |
| `MessageEdits`                                                                                               | the author, channel admins and workspace admins; a deleted message, workspace admins only                                                      |
| `AddReaction`, `RemoveReaction`, `MarkRead`, `MarkThreadRead`, typing                                        | members only                                                                                                                                   |
| `PostCommit`, `Commits`                                                                                      | active members of a private chat                                                                                                               |
| `Welcomes`, `AckWelcome`                                                                                     | the owner of the device                                                                                                                        |

A chat's readers are its members and, for a public channel, anyone in the workspace but those banned from it (`ErrBanned`): a public channel is read without joining it, like its details. Others, workspace admins included, get `ErrNotMember` (`MessageEdits` lets workspace admins in, see its row). Reading is all a non-member does: writing, reacting, voting, pinning, marking read and calls need to join. Live events reach a reader who has not joined only while their socket watches the chat (see [Live events for readers](#live-events-for-readers)); otherwise they catch up with `Events`.

`UpdatePrefs` changes the actor's own preferences: notifications (`all`, `mentions`, `none`), mute and hidden flag. A mute lasts until `MutedUntil`, or until the member turns it off when it has no end; `MutedUntil` alone mutes too. A member reads `Muted` only while the mute is in force: an expired one reads as unmuted, without an end date.

In a private chat, a pending member (see [Private chats](#private-chats)) counts as a non-member for content (`ErrNotMember`): they see the chat and its members, and can leave it.

Every action a workspace admin performs on a chat they do not administer (join, update, add or remove members, roles, bans, delete, delete someone's message, read an edit history or a deleted message) is written to the admin log, subject `chat`, with the action in the metadata.

## Messages

Messages have client-generated UUIDv7 ids, refused when their timestamp is more than [`MessageIDWindow`](messages.go) (5 minutes) from now: this prevents backdating and keeps rows in the right monthly partition. The id is the idempotency key: the author sending it again in the same chat gets the stored message; any other use is `ErrMessageIDUsed`.

- **Body:** light Markdown, trimmed (leading spaces kept for code blocks), at most `chats.message.max_length` characters. Mentions are `<@user-id>` tokens, kept in `mentions` for chat members only; `@channel` and `@here` set flags.
- **Seq:** a message takes the chat's next seq, its `message.created` event shares it. The timeline (`Messages`) is ordered by seq and leaves thread replies out; `before`/`after` are seqs, `around` a message id (its thread root for a reply).
- **Threads:** a reply has `thread_root`, a top-level, non-system, non-deleted message of the chat. It bumps the root's `thread_replies_count` and `thread_last_reply_at`; its author, the root's author and the people mentioned follow the thread. Reads (`Messages`, `Thread`, `Pins`, `Search`) give each root of a thread the reader follows its `UnreadReplies`: the replies by others after their thread read position (`MarkThreadRead`), up to 100.
- **Quote reply:** `reply_to`, any message of the chat.
- **Activity:** a text message bumps `last_message_at` and `messages_count`, and shows the chat again to the members who hid it.
- **Edit:** the previous body, mentions, payload (a bot's [actions](#actions), and whether it is [dimmed](#dimmed-messages)) and files (their id, name, media type, size and dimensions) go to `chats_messages_edits` (versions from 1); `edited_at` is set. `EditParams.Files` replaces the attachments (see [Attachments](#attachments)).
- **Bots mentioned:** the members a message newly mentions (on an edit, those it did not mention before), its author left out, are told to the workspace's integrations as a `bot.mentioned` change (see [integrationevents](../integrationevents/README.md)): an integration whose bot is among them is asked. A bot not in the chat is never mentioned (plain text, as anyone's), `@channel` and `@here` reach no bot, and encrypted messages tell nothing.
- **Delete:** a tombstone. `deleted_at`/`deleted_by` are set and reactions removed; body, mentions, attachments and edit history stay for data governance. Members get the message without content nor attachments; only `MessageEdits` reveals them, to workspace admins.

### Actions

The bot of an integration may put up to 5 buttons under its messages (`SendParams.Actions`, [actions.go](actions.go)), but not under a poll. They are in the message's `payload.actions`, each with:

| Field        | Description                                                                                                                                                          |
|--------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `name`       | What the button shows, by locale (`en_US` required, 64 characters each). A live event is the same for everyone, so all the languages are sent and the client chooses |
| `style`      | `primary`, `danger` or `info`; plain when absent                                                                                                                     |
| `icon`       | `{name, position}`: a [Lucide](https://lucide.dev/icons) icon beside the name, on the left unless `position` is `right`. It only decorates, a disabled button too    |
| `target`     | What it does, below                                                                                                                                                  |
| `disabled`   | The button only shows its name, greyed out: no `target`, `expires_at` nor `once`. To say what happened in place of a button ("Form filled, thanks")                  |
| `expires_at` | When it stops working. Clients stop showing it as usable; the server refuses a callback used later                                                                   |
| `once`       | For a callback: it works for the first person who uses it only. For a form: for the first who completes it                                                           |
| `used`       | `{by, at}`: who used a callback or a form that works once, set by the server                                                                                         |

| `target.type`                              | Does                                                                 | Needs                                                                                                                                         |
|--------------------------------------------|----------------------------------------------------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------|
| `page`, `task`, `chat`, `event`, `project` | Opens the item                                                       | `id`, of an item the bot sees. The server adds the task's `number` and the event's `calendar`, for links                                      |
| `url`                                      | Opens a link in a new tab                                            | `url`: https, without credentials, 2048 characters at most                                                                                    |
| `settings`                                 | Opens the integration's own settings. Clients show it to admins only | A `settings_url` in the manifest                                                                                                              |
| `integration`                              | Opens the integration's page. Clients show it to admins only         |                                                                                                                                               |
| `reminders`                                | Opens the reader's reminders                                         |                                                                                                                                               |
| `callback`                                 | Tells the bot (`message.action`)                                     | `key` (128 bytes at most, unique in the message), and `message.action` in the manifest's events                                               |
| `form`                                     | Opens a [form](#forms)                                               | `key`, as for a callback, and `form.submitted` in the manifest's events. `form`: the first form, 8 KiB at most; without it, `form.opened` too |

- **Checks.** `Send` and `EditMessage` refuse wrong actions with an `*InvalidActionsError` listing what is wrong, and those of anyone but a bot with `ErrActionsNotAllowed`. An action gives no access: someone who may not see its item gets the usual "not found".
- **Icons.** Only the shape of a name is checked (64 lowercase letters, digits and dashes at most), not that Lucide has it: its list changes with each version, and a client that does not know one shows the button without. `left` is stored as no position, so that saying it or not is no change. An integration for which the server is too old sends its forms again without icons (see the [SDK](../../../pkg/integration/README.md#icons)).
- **Editing.** `EditParams.Actions` replaces them: nil keeps them, an empty list removes them. The text may stay as it is. A callback or a form that works once stays used when it is given again with its key; another key makes it work again.
- **Callbacks.** `UseAction`, for the members of the chat, tells the bot who used it, through [integrationevents](../integrationevents/README.md). One that works once is marked as used in the same transaction (`message.updated`): of two people at once, the second gets `ErrActionOver`. It answers `ErrActionUnheard` when the integration is removed, not set up, off, or no longer asks for the event, or when its bot is no longer in the chat: the event would not reach it. Nothing is marked as used, and the button works again once the bot is back. In a chat closed or archived, it is `ErrReadOnly`. Bots use none (`ErrForbidden`).
- **Events** are found by the [calendars](../calendars/README.md), which use this package: they register with `SetEventLocator`.

### Dimmed messages

A bot dims its message (`payload.dimmed`) once it is no longer to be dealt with: clients show it greyed, so that what is left to do stands out in the chat. It is only about the look: who dealt with it and when are in the bot's own text.

- **Setting it.** `SendParams.Dimmed`, or `EditParams.Dimmed`: nil keeps it as it is, and false shows the message as usual again. It may be the only change of an edit.
- **Who.** Only a bot, on its own messages, but not on polls (which are never edited) nor encrypted ones: `ErrDimmedNotAllowed`.
- **Nothing else changes.** The actions keep working, nobody is notified and the unread counts stay. As any edit, it is told live (`message.updated`) and the history keeps the previous version.

### Forms

A button of type `form` opens a form of the integration in the apps: it describes groups of inputs, texts and buttons, and the apps draw it. What a form is, and how its values are checked, is in [`pkg/integration/forms`](../../../pkg/integration/forms/README.md), which the SDK shares; the rest is in [forms.go](forms.go), [forms_access.go](forms_access.go) and [forms_sweep.go](forms_sweep.go).

```mermaid
stateDiagram-v2
  [*] --> waiting: button without form
  [*] --> open: form in the button
  waiting --> open: form, errors, or no answer in 60 s
  open --> waiting: submitted
  waiting --> done: done
  open --> canceled: canceled
  waiting --> canceled: canceled
  waiting --> failed: no first form in 60 s
```

| Method       | Who        | Does                                                                                                                                                                                                          |
|--------------|------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `OpenForm`   | A member   | Opens the form of a button, or gives back the one they are filling in: one per person and button. Without a form in the button, the bot is asked for it (`form.opened`)                                       |
| `Form`       | Who opened | Reads it, without its `context`                                                                                                                                                                               |
| `SubmitForm` | Who opened | Checks everything again (membership, button, bot, number, rules, items picked), then tells the bot (`form.submitted`). A `*BrokenRulesError` gives the rules broken by input, never the values                |
| `CancelForm` | Who opened | Ends it                                                                                                                                                                                                       |
| `AnswerForm` | The bot    | Takes the next step, errors, or the end. Only for the last submission, once (`ErrFormAnswered`); a late answer is taken as long as nothing was submitted since. An `*InvalidFormError` lists everything wrong |

- **Items picked** (members, chats, projects, labels, pages) must be seen by the person (`not_found` otherwise) and by the bot (`bot_access`), 200 at most in one submission. With a button that skips the rules (`validate: false`), those not seen are left out instead.
- **Time zone.** `today`, `now` and the event follow the zone of the person's profile, else the workspace's. The form tells which one (`TimeZone`), for the apps to check dates as the server does.
- **People only.** A button with `people_only` refuses AI apps (`ErrPeopleOnly`), told by [viaapp](../viaapp/README.md).
- **Context.** What the integration keeps in a form for itself (`context`) only goes back to it: messages are read, sent live and told without it (`payloadForApps`).
- **Live.** Each change is told to the sockets of the person who opened the form, on all their devices, as a `form.updated` [frame](../realtime/README.md#forms) (`{id, state, submission}`). The apps then read the form.
- **Sweep.** `SweepForms`, every 5 s on each server, opens again the forms not answered within 60 s (`failure` `timeout`; `failed` without a first form), cancels those of removed integrations, and deletes those left for an hour (told as `expired`). Deleting a message cancels its forms.
- **Privacy.** What was typed is dropped as soon as the form is over. It is never in the logs, the metrics, the errors, the search nor the exports; the event told to the bot keeps it as long as any event.

### Bots that only send

In a direct chat with a bot whose [manifest](../integrations/README.md#manifest) says `"direct_chats": "read_only"`, people cannot send messages, files or polls, edit a message, nor start a call: `ErrBotOnlySends`, which is also an `ErrReadOnly`. They still react, pin, vote, mute, use the actions, fill in forms and delete their own messages. The chat's state stays `open`; the bot posts as usual, and hears its mentions in channels.

System messages (`kind` `system`, no author) tell members what changed; their `payload` is a [`SystemData`](system.go): `members_added`, `member_joined`, `member_left`, `member_removed`, `chat_renamed`, `chat_archived`, `chat_unarchived`. They take a seq like any message but do not count as activity. Direct chats have none.

### AI apps

A message sent with an AI app through MCP (see [viaapp](../viaapp/README.md)) stores the app (`Message.ViaApp`, `via_app` in the live and replayed events). The `message.created` event carries the context's mark, with the app's logo URL of when it was sent. Encrypted messages are never marked: the MCP server cannot post in private chats.

## Topics

A topic is the chat of a task (`subject_type` `task`, unique per task). `OpenTopic` returns it, creating it the first time with the task's creator and assignee, and makes the actor a member; anyone who can see the task may (members of a private project, workspace admins, anyone for a public project), others get `ErrNoSuchTask`. The bot of an integration does it as any member, to put [buttons](#actions) on a task it created for example. Project admins are added as topic admins.

Once-only handlers on `ChannelNormal` keep topics in line with their task:

| Event                                          | Effect                                                                                           |
|------------------------------------------------|--------------------------------------------------------------------------------------------------|
| `TaskUpdated`, `TaskCompleted`, `TaskArchived` | `SyncTopic`: name `#<number> <name>`, `closed` while completed or archived, a new assignee joins |
| `TaskDeleted`, `ProjectDeleted`                | `ArchiveOrphanTopics`: topics whose task no longer exists are archived                           |
| `ProjectRemovedMember`                         | `RemoveFromProjectTopics`                                                                        |
| `ProjectGrantAdmin`, `ProjectRevokeAdmin`      | `SetProjectTopicsRole`: project admins are topic admins                                          |

Each change posts its events and system messages (`topic_closed`, `topic_reopened`, `chat_renamed`, `members_added`, `member_removed`, `chat_archived`). `subject_sync` keeps the last synced assignee, so a member who left is not added back on every change of the task. Topics cannot be renamed, deleted or joined through the chat routes; their admins and workspace admins manage them like channels.

## Attachments

Files are registered for a chat through the [files resource](../rest/resources/files/README.md) (`POST /files` with `chat`, checked by `CheckUpload`: members of a writable chat; a private chat only takes encrypted files, see [Private chats](#private-chats)). `Send` attaches up to `chats.message.max_files` of them, in order; each must be ready, registered for this chat by the sender, and never attached (`ErrInvalidFile`). A message with files may have no text. Messages carry their attachments' id, name, media type, size and image dimensions; the bytes are read through the file routes.

`CheckFileAccess` decides who reads a chat file; any refusal is `ErrNoSuchFile`, so its existence is not revealed:

| File                 | Readers                                                   |
|----------------------|-----------------------------------------------------------|
| not sent yet         | its uploader                                              |
| attached             | the chat's readers (see [Permissions](#permissions))      |
| of a deleted message | workspace admins, each download recorded in the admin log |
| of a deleted chat    | nobody                                                    |

Editing a message may replace its attachments, in the order given: `EditParams.Files` nil keeps them, an empty list removes them. Files the message does not have yet pass the checks of `Send`; a message is left with a text or files (`ErrEmptyMessage`), and the limit only counts when the list grows. A voice message and an encrypted one keep theirs (`ErrFilesFixed`). `InvalidFilesError` names the files refused, and `TooManyFilesError` gives the limit.

A file an edit removed is marked (`files.removed_at`), not deleted. `CheckFileAccess` then lets only these read it: its uploader while in the chat, the chat's admins and workspace admins (recorded in the admin log, `download_removed_file`). Its uploader may delete it, or put it back in the same message; no other message takes it.

Deleting a message keeps its attachments for data governance, hidden from members like its text; the edit history shows them to workspace admins. Deleting a chat deletes its files and their bytes once committed; `SweepOrphanFiles`, run daily with the partitions job, removes any file whose chat no longer exists (a failed or skipped removal).

**Voice messages** (outside private chats, where they are encrypted files with their metadata in the ciphertext) are messages with exactly one `audio/*` file and a [`Voice`](attachments.go) in `payload.voice`: `duration_ms` (up to 15 minutes) and `waveform` (up to 256 samples from 0 to 255), both measured by the client; the server does not decode audio. The file may not exceed what [`MaxVoiceBitrate`](attachments.go) (192 kbit/s) over the declared duration gives, plus 256 KiB ([`MaxVoiceSize`](attachments.go)), so a duration that lies is refused (`ErrInvalidVoice`).

## Reactions

One emoji per reaction: one Unicode emoji, validated by the server with [`pkg/emoji`](../../../pkg/emoji/README.md) (pictographs, flags, keycaps, with skin tones, variation selectors, joiners and tags; no standard shortcodes), or `:shortcode:` of a [custom emoji](../customemoji/README.md) of the workspace, not deleted; at most `emoji.MaxReactions` (50) distinct emoji per message. Adding and removing take a seq (`reaction.added`, `reaction.removed`); repeating either does nothing. Deleted messages take none and lose theirs. `Messages` and `Thread` return each message's reactions with who reacted, in the order the emoji were first used.

A reaction with a custom emoji takes the emoji row with `FOR SHARE` (`ShareLiveWorkspaceEmoji`) before the chat, removing one too: its deletion, which locks it `FOR UPDATE`, waits for them, then removes every reaction with it in its transaction (`RemoveEmojiReactions`, a `reaction.removed` for each one on a message not deleted, chats locked in order). No reaction with a deleted emoji is left, and none is added after. Removing a reaction with a deleted custom emoji does nothing.

## Read state and sync

- `MarkRead` and `MarkThreadRead` move the actor's position forward, never past the chat's `last_seq`. They take no seq and lock nothing: in a large channel each message is followed by a read from every member. The new position is relayed live to the reader's other devices (`chat.event` frames carrying `member.read` or `thread.read`, without seq). Sending a message moves its author's own position to it.
- `Sync` returns, for each chat of a user, `last_seq`, the read position and unread counts up to [`UnreadCap`](reads.go) (100, shown as "99+"): unread messages of the main timeline by others (neither system nor deleted), those mentioning the user, `@channel` or `@here`, and followed threads with unread replies, with `unread_thread`, the root of the one whose latest unread reply is the most recent (none without unread threads). Both are read from the same rows, so they agree, and follow thread reads, new replies and unfollows: clients sync again on those events. For a private chat, `devices` is a digest (MD5) of its members and their active encryption devices: it changes when a member joins or leaves, or adds or revokes a device (a new identity revokes them all). A client keeps the digest of its last reconciliation of the chat's MLS group and reconciles only the chats whose digest differs, so a normal load checks none.
- `UnreadMentions` counts a user's unread mentions across the chats of a workspace as `Sync` counts each chat's (up to 100 a chat), muted chats left out, in one query; 0 when the workspace has no chats (Home).
- `Events` returns a chat's change log after a seq to a reader, by pages of up to 1000, leaving out events meant for other users (seqs may skip). When the first missing change is older than `chats.events.retention_months`, it is `ErrEventsExpired`: the client reloads the latest messages.

## Pins

Any member pins (`PinMessage`) or unpins (`UnpinMessage`) any message that is not deleted, up to [`MaxPins`](pins.go) (100) per chat; pinning twice does nothing. Each pin is a change of the chat (`message.pinned`, `message.unpinned`) and a pin posts a `message_pinned` system message. Deleting a message unpins it. `Pins` lists a chat's pinned messages, most recently pinned first; reads mark messages `Pinned`.

## Polls

`Send` with `Poll` posts a `poll` message, its body being the question: 2 to 20 distinct options of up to 200 characters, single or multiple choice, optionally anonymous, optionally open to new options (`OpenOptions`), optionally closing at a date; no attachments (`ErrInvalidPoll`). Polls are not editable.

- `Vote` replaces the actor's votes by the given option indexes (one unless multiple choice, `ErrInvalidVote`); none retracts them. A closed poll (closed early, or past its date: checked on each vote, no job) refuses votes (`ErrPollClosed`). Each vote is a `poll.voted` change carrying the counts, and the voter unless the poll is anonymous.
- `AddPollOption` adds an option at the end of an open poll with `OpenOptions` (`ErrFixedOptions` otherwise): any member who can vote, the author included. The option is trimmed, up to 200 characters, not already there, and the poll keeps at most 20 options (`ErrInvalidPollOption`); concurrent additions are serialized on the poll's row. It does not vote for the option. Each addition is a `poll.option_added` change carrying the counts, the option (`index`, `text`), and who added it unless the poll is anonymous.
- `ClosePoll`: its author, the chat's admins and workspace admins (admin log); a `poll.closed` change and a `poll_closed` system message.
- Reads give each poll message its `Poll`: options with their counts and voters (not for anonymous polls), whether it is closed, and the reader's own votes, also in anonymous polls.

## Working hours

A workspace may refuse, outside its [working hours](../workhours/README.md), writing in chats (sending, editing and deleting messages, reactions, poll votes, options and closing, pins; private chats included) and starting or joining calls: `ErrOutsideWorkHours`, but for its exempt members. Reading stays open, and calls going on are not ended.

## Calls

The lifecycle, records and access tokens of calls run here; media flows through the SFU ([`cmd/sfu`](../../../cmd/sfu/README.md), which documents the protocol browsers speak with it), with STUN/TURN ([`cmd/turn`](../../../cmd/turn/README.md), which checks the TURN credentials with `calls.turn_secret`). The SFU closes a call's room on `call.ended`, and publishes `CallDeviceLeft` (normal channel) for a device whose socket dropped and did not come back within its grace period: `HandleCallDeviceLeft` makes it leave the call, as if it had left itself. It publishes `CallQuotaReached` when it ended a room out of call hours: `HandleCallQuotaReached` ends the call (`quota`). Private chats have calls too: the server only handles their signaling, and their media is not end-to-end encrypted.

| Method                 | Who                                                       | Effect                                                                                                   |
|------------------------|-----------------------------------------------------------|----------------------------------------------------------------------------------------------------------|
| `StartCall`            | members of a writable chat                                | starts a call (one per chat) with a call message, or joins the ongoing one; direct chats and groups ring |
| `JoinCall`             | members                                                   | adds a device, within the call size (`ErrCallFull`)                                                      |
| `LeaveCall`            | members                                                   | removes a device; the call ends when nobody is left (`empty`)                                            |
| `DeclineCall`          | members                                                   | `call.declined`; ends a direct chat's call                                                               |
| `EndCall`              | who started it, chat admins, workspace admins (admin log) | ends it for everyone (`initiator`, or `admin`); `EndedBy` tells who                                      |
| `OngoingCall`, `Calls` | readers                                                   | the ongoing call; the history, most recent first                                                         |

The call size counts people, not devices: the workspace setting `chats.call.max_participants` (within the instance cap `calls.max_participants_cap`), lowered to the `call_participants` of the workspace's [plan](../plans/README.md) when it has one. The plan also caps `chats.group.max_members` (`group_members`), `chats.message.max_length` (`message_length`), the most files per message (`message_files`) and the sync window in months (`sync_months`), and its `chats` feature is registered for the chat settings it gates. Room tokens carry it (`roomtoken.Claims.MaxPeople`) so the SFU enforces it too.

A workspace whose quota has `call_hours` has that many hours of calls per calendar month (UTC, from [`MonthStart`](quota.go)): the duration of its calls, whoever and however many are in them, a call across months counting in each. Once they are used up, no call starts or is joined (`ErrCallQuota`). Room tokens carry when the room must end (`roomtoken.Claims.EndsAt`): the hours left, shared evenly by the workspace's calls going on, so the SFU ends the room then and publishes `CallQuotaReached`. The sweep also ends the calls of workspaces past their hours, should a call outlast its share.

Ending a call records why (`end_reason`), and who when someone did (`ended_by`):

| Reason      | When                                                                                                                                             | `ended_by`        |
|-------------|--------------------------------------------------------------------------------------------------------------------------------------------------|-------------------|
| `empty`     | the last device left (or the SFU lost it)                                                                                                        | the last to leave |
| `initiator` | who started it ended it for everyone                                                                                                             | them              |
| `admin`     | a chat admin or a workspace admin ended it for everyone (admin log); for an event's call, its creator, or the change that left it without a call | the admin         |
| `quota`     | the workspace used up its monthly call hours                                                                                                     |                   |
| `missed`    | nobody answered, and nobody invited by email is awaited, within [`CallRingTimeout`](calls.go) (1 min)                                            |                   |
| `declined`  | declined in a direct chat                                                                                                                        | who declined      |
| `expired`   | it went on for [`CallMaxDuration`](calls.go) (12 h)                                                                                              |                   |

It settles the `call` message's payload (`state`: the reason; `duration_s`; `people`; `guests`, how many, without naming them) and posts `message.updated` and `call.ended`. `SweepCalls`, every 30 s under `db.RunExclusive("chats.calls")`, ends the calls missed, expired or out of call hours.

Starting or joining returns a [`CallAccess`](calls_access.go): the SFU address and a [room token](../roomtoken/README.md), the STUN servers of the instance setting `calls.ice_urls`, and the TURN servers that [`callnodes`](../callnodes/README.md#choosing-the-turn-servers) chooses for the device, with credentials. The TURN servers of `calls.ice_urls` are only given when it has none to choose. Each is absent until configured, and lasts [`CallAccessTTL`](calls_access.go) (1 h).

[`callnodes`](../callnodes/README.md#placing-a-call) chooses the SFU at the first join, saved with the call (`chats_calls.node`) until it ends. When SFUs are registered but none can take the call, it is not started or joined: `ErrNoMediaServer`. When an SFU with calls is deleted, or silent for 5 minutes (`CallNodeLost`), they end as `empty`.

### Guests in calls

People from outside the workspace join the calls of public channels open to messages when who started the call invited them by email. The [`guests`](../guests/README.md#calls) package holds their invitations and checks them; here is what happens in the call.

- `HostedCall` gives a call its starter may invite to: `ErrNotCallStarter` for anyone else, `ErrNotPublicChannel` for another chat.
- `JoinCallAsGuest` needs a member in the call (`ErrNobodyInCall`). Guests count in its size. A call ends when its last member leaves, guests in it or not.
- Participants who are guests have `External` and their `Name`. They are in `chats_calls_guests`, deleted with the guest.
- Their room token says so (`roomtoken.Claims.Guest`) and lasts [`GuestCallAccessTTL`](calls_access.go) (10 min).
- A guest has `MaxGuestDevices` (3) devices in a call at most. When one leaves (`LeaveCallAsGuest`), the SFU closes its connection with `4401` and refuses the tokens given to it before: a guest who is not shown in the call does not follow it.
- `RemoveCallGuest` takes one out, and publishes `CallGuestRemoved`: the SFU closes their connections with `4403` and refuses the tokens given before.
- A call somebody was invited to by email is not `missed` while its starter waits alone.

### Bots in calls

The bot of an [integration](../integrations/README.md#bots) may take part in a call, to transcribe it for example ([calls_bots.go](calls_bots.go)). It only listens, and only to the people who let it. In the calls of public and closed channels, of topics and of calendar events, never of direct chats, groups or private chats (`ErrBotNotAllowedInCall`); one bot per call (`ErrBotAlreadyInCall`).

| Method                                                      | Who                                                                 | Effect                                                                                                                          |
|-------------------------------------------------------------|---------------------------------------------------------------------|---------------------------------------------------------------------------------------------------------------------------------|
| `InviteBot`, `InviteBotToEvent`                             | who started the call, even once they left; the creator of its event | invites a bot, in the chat or not; `call.invited` to its integration. It may name a project, told to the bot if it sees it      |
| `RemoveBot`, `RemoveBotFromEvent`                           | the same                                                            | takes it out, or cancels its invitation                                                                                         |
| `CallsOfBot`, `CallOfBot`                                   | the bot                                                             | what its calls are about: the channel, the task of the topic with its project, or the event, and the people                     |
| `JoinCallAsBot`                                             | the bot, within `BotInvitationTTL` (1 min)                          | gives its reason and the link to its privacy terms the first time, and lets it in the SFU's room; again after a lost connection |
| `LeaveCallAsBot`                                            | the bot                                                             | leaves, or refuses the invitation                                                                                               |
| `RefuseCallAsBot`                                           | the bot, before it joins                                            | refuses the invitation; who invited it is notified, with its reason if any                                                      |
| `CallConsents`, `EventCallConsents`, `GuestCallConsents`    | the people in the call                                              | for each bot that joined: its reason and link, their own answer, and whose audio it gets                                        |
| `AnswerCallBot`, `AnswerEventCallBot`, `AnswerGuestCallBot` | the people in the call                                              | accept or refuse, on all their devices, as often as they want                                                                   |

- **Presence.** A row of `chats_calls_bots` is one presence of a bot in a call, whose id is that of `Call.Bots`: the same after a lost connection, another when it is removed, then invited again. Its state is `invited`, `listening` or `disconnected`, told by the SFU. `Call.CanInviteBot` and `Call.CanRemoveBot` are the reader's rights: set on what they read, never in live events.
- **Consent.** People, guests included, are asked by each presence of a bot. Who did not answer is not heard. Accepting takes a device in the call (`ErrNotInCall`); who took part in it may refuse until it ends. The other people see whose audio the bot gets, never who refused; the bot is told each answer (`call.consent_changed`). The [SFU](../sfu/README.md) applies it: it forwards nothing of theirs to the bot before the API says they accepted, and cuts a refusal at once.
- **Reason and privacy link.** Per language, `en_US` required (`InvalidBotTextsError`): plain text of up to `MaxBotReasonLength` (500) characters, and an https address. They never change during the call (`ErrBotTextsChanged`): people answered to them.
- **Records.** Every answer is kept in `chats_calls_bots_answers`, with the language the person was shown, as long as the history of the call; a guest's go with them. The call message names the bots that took part apart from the people.
- **Events with a bot.** A bot among the attendees is invited when the call starts, in the name of the event's creator, unless it was removed from the call of this occurrence before. One that cannot come does not keep the call from starting.
- **Sweep.** `SweepCallBots`, every 10 s on one instance at a time, ends the invitations nobody answered (who invited gets the notification `call.bot_not_joined`, `NotificationBotNotJoined`: `{bot, name, call, chat}`, or `event` and `occurrence` instead of `chat`; a refusal sends it too, with `refused: true` and `reason`, by locale, when the bot gave one), and takes out the bots whose integration was turned off or removed.
- **SFUs.** Bots only go to an SFU that knows them ([`TakesBots`](../callnodes/README.md#bots)), `ErrNoMediaServer` otherwise. They do not count in the size of the call, nor keep it going.

### Calls of calendar events

A calendar event may have a call without a chat ([calls_events.go](calls_events.go)). The [`calendars`](../calendars/README.md#calls-of-events) package decides who may join it and when; the rest is the same: the call size, the monthly call hours, the working hours, the media server and the 12 h at most. It needs the workspace's chats (`ErrDisabled`).

- The call's `Chat` is zero; it has `Event`, and `Occurrence` (its original start) for a series. One goes on at once for each (`EventTarget`).
- `StartEventCall`, `JoinEventCall`, `LeaveEventCall`, `EndEventCall` and `EventCalls` mirror the methods of chats' calls. There is no message, ring or decline, and the call is never `missed`: its starter may wait alone.
- `EndEventCalls` and `MoveEventCalls` follow a change of the event, in its transaction. A call whose event is gone is ended by the sweep.
- Changes are told as `event.call_started`, `event.call_updated` and `event.call_ended`, [live events of calendars](../calendars/README.md#live-events) with `{calendar, event, occurrence, call}`. The end is told to the SFU with `CallEnded`.

## Call backgrounds

Clients blur a call's background or replace it with an image: the app's own images, and the workspace's custom backgrounds when the workspace setting `chats.call.custom_backgrounds` allows them (`ErrBackgroundsDisabled` otherwise). A custom background is an image file (JPEG, PNG or WebP, up to [`MaxBackgroundSize`](backgrounds.go), 10 MB), its owner's; shared, the whole workspace sees it.

1. The client registers the image with the [files resource](../rest/resources/files/README.md) (`POST /files` with `background`, checked by `CheckBackgroundUpload`), then uploads it.
2. `AddBackground` makes the ready file one of the actor's backgrounds, shared or not. The background's id is its file's.

| Method                | Who                                                                                     | Effect                                                   |
|-----------------------|-----------------------------------------------------------------------------------------|----------------------------------------------------------|
| `Backgrounds`         | any workspace member                                                                    | the shared backgrounds and the actor's own, newest first |
| `AddBackground`       | the file's uploader                                                                     | adds a background, within the limits                     |
| `SetBackgroundShared` | its owner shares it, within the limits; its owner or a workspace admin stops sharing it | shares it or stops                                       |
| `DeleteBackground`    | its owner; a workspace admin for a shared one                                           | deletes it with its file                                 |

Limits: [`MaxBackgrounds`](backgrounds.go) (5) per person, [`MaxSharedBackgroundsPerUser`](backgrounds.go) (3) of them shared, [`MaxSharedBackgrounds`](backgrounds.go) (50) shared per workspace (`ErrTooManyBackgrounds`, `ErrTooManySharedBackgrounds`), checked under a per-user lock. Background files are left out of the workspace file list and of documents; `CheckBackgroundFileAccess` lets their uploader read them, and the whole workspace once shared. Someone else's private background is `ErrNoSuchBackground`, even for workspace admins. Images only for now; videos may come later.

## Private chats

Private chats (channels, groups and direct chats) are end-to-end encrypted with MLS. The server is the delivery service: it orders commits and keeps welcomes, never parsing MLS content nor seeing message content.

![MLS workflow diagram](mls-workflow.png)

<details>
<summary>Text version</summary>

```
Active member's device            Server (chats)                              Pending member's device
                                  chat created: generation 0, epoch 0,
                                  creator active, others pending
commit + welcomes  ─────────────► POST /chats/{id}/mls/commits
 (generation, epoch)               generation ≠ chat's → 409 generation
                                   epoch compare-and-set → 409 epoch
                                   store commit and welcomes,
                                   confirm the welcomed members  ── mls.commit ──► everyone
                                                                 ── welcome ────► GET /chats/mls/welcomes
                                                                                  join, DELETE the welcome → active
GET .../mls/commits?from=epoch ───► commits of the current generation
POST .../messages ────────────────► stored if generation = chat's and epoch ≤ chat's
 (ciphertext, generation, epoch)

Generation restart (members left, none active):
new identity of the last active member ─┐
last active member leaves / removed  ───┴─► generation + 1, epoch 0,
                                            commits and welcomes deleted,
                                            mls.reset + encryption_restarted
                                            founder: the new-identity member (active at once),
                                            or the first pending member to commit at epoch 0
                                            └─► back to commits
```

</details>

- **Creation.** `OpenDirect`, `CreateGroup` and `CreateChannel` with visibility `private` need the workspace setting `chats.private.enabled` (`ErrPrivateUnavailable`) and the creator's [e2ee](../e2ee/README.md) identity (`ErrNoIdentity`). The chat starts at MLS epoch 0, the creator active and the others pending: someone without an identity stays pending until they set one up and a member's client adds their devices.
- **Pending members.** Anyone added to a private chat (at creation or by `AddMembers`) is a request until an admin's client adds their devices to the MLS group: a commit carrying welcomes for their devices confirms them.
- **Commits.** `PostCommit` takes a commit from a device of an active member (`ErrInvalidMLSDevice` for someone else's or a revoked one) at the chat's current generation (`ErrGenerationConflict` otherwise, see below) and epoch, which it then increments; any other epoch is `ErrEpochConflict` (the client fetches the commits and retries). Welcomes are only for active devices of members, pending or not, and carry the generation. Each commit is an `mls.commit` change, with its generation and the members it confirmed. `Commits` lists those of the current generation from an epoch on.
- **Welcomes.** `Welcomes` lists the welcomes waiting for one of the actor's devices in the workspace; `AckWelcome` drops a processed one. Removing someone from a private chat drops their devices' welcomes there at once; a member's client then commits the removal.
- **Content.** Private chats only take encrypted messages: `Send` with `Ciphertext` (up to [`MaxCiphertextSize`](private.go), 64 KiB), the `Generation` and `Epoch` whose keys encrypted it, the chat's current generation (`ErrGenerationConflict`) and an epoch no later than the chat's (`ErrInvalidEpoch`); no body, voice metadata or poll (`ErrEncryptedOnly`). Without its generation or epoch, it is `ErrInvalidCiphertext`. `EditEncrypted` replaces the ciphertext under the same rules, the previous one going to the edit history with its generation and epoch: `MessageEdits` returns each version's `Ciphertext`, `Generation` and `Epoch`, for clients to decrypt with those keys. Reactions and polls are refused (`ErrEncryptedOnly`): reactions travel inside the encrypted messages. Calls work. Ciphertext anywhere else is `ErrNotPrivate`. Search and email notifications leave private chats out, so direct and group messages are never emailed.
- **Files.** Clients encrypt files before upload and register them as [`EncryptedFileMIME`](private.go) (`application/octet-stream`): `CheckUpload` and `Send` refuse any other type (`ErrEncryptedOnly`). The server stores opaque bytes: no image renditions, no voice size check. The real name, type, dimensions and a voice message's duration and waveform go inside the message's ciphertext with the file's key; the name the server keeps should say nothing. An instance whose media type allowlist leaves out `application/octet-stream` cannot take them.
- **Bots.** An [integration's](../integrations/README.md) bot is never in a private chat: `CreateGroup` with a bot, `CreateChannel` private and `AddMembers` to a private chat with one are `ErrBotInPrivate`, and an `Actor` with `Bot` set never sees a private chat (`ErrNoSuchChat`), even one it is in. A direct chat with a bot is the one direct chat that is not encrypted: `OpenDirect` with a bot creates it `closed`, without an MLS group, both members active at once, needing neither `chats.private.enabled` nor an identity; it takes plain messages like any closed chat, and each message there asks the bot (`bot.mentioned`, mentioned or not). Two bots never get one (`ErrBotInPrivate`). Only members read it, as any direct chat.
- **Workspace switch.** With `chats.private.enabled` off, no private chat can be created, so no direct chat or group either, and existing private chats are unavailable: `ListMine` and `Sync` leave them out, and `Get` and every action on them are `ErrPrivateUnavailable`. They are kept untouched and come back when it is turned on again.
- **Recovery switch.** `RecoveryEnabled` reads `chats.private.recovery_enabled` for the [e2ee](../e2ee/README.md) key backups: with it off, the workspace's backup chunks are withheld, so someone who lost every device starts over without its history.
- **Identity changes.** On [`E2EEIdentityUpdated`](../broker/messages/e2ee_identity_updated.go) (handler `chats_private`, normal channel), `OnIdentityChanged` posts a security notice in each of the user's private chats, direct ones included: `security_key_changed` for a new identity (not the first one), which also makes them pending again and drops their welcomes; `device_added`; `device_removed`, which also drops the revoked device's welcomes; `account_restored` when a device restored the account from its key backup. A new identity in a chat where nobody else is active restarts its group (see below).
- **Generations.** A group with members left but none active is stuck: nobody can add devices to it. It then restarts, in the same transaction: `mls_generation` goes up by one, `mls_epoch` goes back to 0 as for a new chat (rather than NULL, which private chats never have), and the previous generation's commits and welcomes are deleted. Messages keep theirs, read with the keys of their own `generation` and `epoch`. Each restart is an `mls.reset` change with the new generation, and an `encryption_restarted` notice (direct chats too) whose `users` are the founders, if any. Two cases:
  - **A new identity** (`security_key_changed`) of the last active member, such as in a chat with oneself, or in a group where everyone else is pending: they found the new group, active at once (their client starts it at epoch 0, as a creator's does), with a `member.updated` change.
  - **The last active member leaves or is removed** (`Leave`, `RemoveMember`, `Ban`) while others remain, all pending: nobody is made active, since the server cannot tell whose devices to trust. The first pending member whose device commits at epoch 0 of the new generation founds it, and becomes active with the members its welcomes confirm; the epoch check makes sure only one does. The same holds for any private chat with nobody active at epoch 0.
  - **Stuck at startup.** As the server starts, `RestartStuckGroups` (once across instances, under `db.RunExclusive("chats.mls_restart_stuck")`) restarts the same way, nobody made active, every private chat with members, none active, past epoch 0: chats stuck before generations existed, or whose last active member was deleted with their account. It is idempotent: a restarted group is at epoch 0.

## Email notifications

`EmailMode` and `SetEmailMode` read and change how a user is told by email, per workspace, about the chat messages they did not read: `batched` (default), `daily` or `off` (`chats_email_prefs`). `SendEmails` runs every 5 minutes under `db.RunExclusive("chats.emails")`, and does nothing while mailing is off:

| Mode      | Messages                                                          | Spacing                                                                                    |
|-----------|-------------------------------------------------------------------|--------------------------------------------------------------------------------------------|
| `batched` | unread [`EmailBatchDelay`](emails.go) (15 min) after they arrived | one email per [`EmailBatchGap`](emails.go) (1 h), none while the user is online (presence) |
| `daily`   | the day's unread messages                                         | one email per [`EmailDailyGap`](emails.go) (24 h)                                          |

An email covers unread messages by others, in chats neither private, muted nor set to `none`, for people only (integrations' bots get none): mentions of the user or `@channel`, replies in followed threads. Direct chats and groups being private, their messages are never emailed. Plain channel and topic messages are never emailed (every chat notifies `all` by default). It lists the latest 10 with the total ([`mails.ChatDigest`](../mailing/mails/chat_digest.go)): chat, author, a one-line excerpt with mentions as names, and the time it was sent in the user's time zone (else the workspace's). `emailed_until` records what was considered, so no message is emailed twice.

## Search

`Search` finds messages in these chats, never deleted messages, each with its chat's name and kind (`SearchResult`) to show where it was said:

| Chat                                  | Searched                                                         |
|---------------------------------------|------------------------------------------------------------------|
| Public channel                        | always, joined or not, unless the actor is banned from it        |
| Closed channel, topic                 | only when the actor is a member                                  |
| Archived topic (its task was deleted) | only when the actor is a member and the search names it (`Chat`) |
| Private chat (direct, group, channel) | never: end-to-end encrypted, the server can't read it            |

Archived channels and closed topics (their task completed or archived) are searched like open ones.

A result from a public channel the actor hasn't joined opens like any of its messages: public channels are read without joining (see [Permissions](#permissions)).

Postgres full text, language-neutral: the `simple` configuration over unaccented text (no stemming), so mixed-language workspaces behave the same. The query keeps letters and digits only, up to [`MaxSearchWords`](search.go) (10) words, each a required prefix: "réu plan" finds "Réunion de planning". An expression GIN index on `chats_message_search(kind, body, deleted_at)` (an immutable SQL function) serves it, so no column is stored. Filters: a chat, an author, dates (UUIDv7 bounds of the ids, which skip monthly partitions); newest first, or by relevance (`ts_rank`); pages of up to 100, with whether more follow.

### Quotes

`Quote` reads one message for a reader showing it elsewhere (a document quoting it): `ErrNoSuchMessage` when there is none in the workspace, and the chat's errors (`ErrNoSuchChat`, `ErrNotMember`, `ErrBanned`, `ErrPrivateUnavailable`, `ErrDisabled`) when the reader may not read it, as for `Messages`. A deleted message keeps its date and author without content; an encrypted one has its ciphertext and epoch.

`RequireReader` returns a chat the actor may read, with the same errors, for features beside chats: the reminders a member sets from a chat with `/remindme` (see [documents](../documents/README.md)).

### Grantable chats

`SearchGrantable` lists, by name, the chats whose participants a user can grant access to (to a document, for instance): the chats the user takes part in and the public channels, but direct chats (grant their members instead) and archived chats, with their members count.

## Live events for readers

A socket watches a chat it may read without being a member with the realtime [`chat.watch`](../realtime/README.md#watching-chats) frame; `CheckWatch`, the watch checker, applies the rule of `Messages`. `deliverEvent` then sends the chat's chat-wide events (those without explicit recipients: messages, edits, deletions, reactions, pins, threads, polls, calls, member and chat changes) to its watchers who are not members, as `chat.event` frames. Typing and events for some users only (read positions) never reach them. Before each delivery it checks they may still read the chat: watchers who joined stop watching (they get events as members, no duplicates), and so do those banned since; when the chat is no longer a public channel, or is deleted, every watcher stops, after getting that `chat.updated` or `chat.deleted`. Removal from the workspace closes the user's sockets. Watchers are best effort: a failure is logged, never redelivered.

## Typing

`chats` handles the `typing` client frame of [realtime](../realtime/README.md): `{type: "typing", workspace, chat, data: {thread?}}`. A member's frame is throttled to one per [`TypingInterval`](typing.go) (2 s) per chat and instance, then relayed to the chat's other members through Redis only, as `{type: "typing", workspace, chat, data: {user, thread?}}`. Frames from non-members are dropped.

## Message quota

When the workspace's quota sets a `messages` limit, `Send` refuses (`ErrQuota`) once the sum of its chats' `messages_count` reaches it. The sum is cached [`MessageCountTTL`](quota.go) (30 s) per instance, and each instance adds its own sends to it, so a workspace may exceed its quota slightly; no hot counter row is locked. System messages do not count.

## Change log

Every change takes the chat's next `last_seq` under the chat row lock, is written to `chats_events` and published as `ChatEvent` on `ChannelChat` (routed by workspace) in the same transaction. When the chats handler owns the transaction, it flushes the events right after the commit; in a caller's transaction, the outbox processor sends them.

| Event                                            | Data                                                                                                  | Recipients                      |
|--------------------------------------------------|-------------------------------------------------------------------------------------------------------|---------------------------------|
| `chat.created`                                   | kind, visibility, state, name, description, members; `peer` for a direct chat                         | members                         |
| `chat.updated`                                   | the chat's new kind, visibility, state, name, description; for a direct chat, members and `peer`      | members                         |
| `chat.deleted`                                   | none; no seq (the log goes with the chat)                                                             | the members before deletion     |
| `member.joined`                                  | users, by                                                                                             | members                         |
| `member.left`                                    | users, by                                                                                             | members, and the users who left |
| `member.updated`                                 | users and role, a member pending again or founding a restarted group, or the member's own preferences | members, or only the member     |
| `message.created`                                | the message (seq: the message's own)                                                                  | members                         |
| `message.updated`                                | the edited message                                                                                    | members                         |
| `message.deleted`                                | the tombstone                                                                                         | members                         |
| `reaction.added`, `reaction.removed`             | message, thread root, user, emoji                                                                     | members                         |
| `message.pinned`, `message.unpinned`             | message, by                                                                                           | members                         |
| `call.started`, `call.updated`, `call.ended`     | the call with its participants and bots                                                               | members                         |
| `call.declined`                                  | call, user                                                                                            | members                         |
| `poll.voted`, `poll.closed`, `poll.option_added` | message, thread root, counts, user (not anonymous), the added option                                  | members                         |
| `mls.commit`                                     | generation, epoch, sender, device, members confirmed                                                  | members                         |
| `mls.reset`                                      | generation: the new one, at epoch 0                                                                   | members                         |

A direct chat's `chat.created` and `chat.updated` are stored with both members; each recipient gets its own `peer` (the other one), added on delivery and by `Events`, so the frame is sent to each member separately.

Each instance with sockets for the workspace delivers the events it receives as `chat.event` frames (see [realtime](../realtime/README.md)), to the recipients' local sockets.

## Partitions

`chats_messages`, `chats_messages_edits`, `chats_messages_reactions`, `chats_messages_files` and `chats_events` are split by month on their UUIDv7 ids (`chats_uuidv7_floor`), with a catch-all `DEFAULT` partition each. `MaintainPartitions`, run at startup and daily under `db.RunExclusive("chats.partitions")`:

1. creates the partitions of the current month and the [`PartitionsAhead`](partitions.go) (3) next ones (`chats_ensure_partitions`);
2. drops the change log months older than the instance cap `chats.events.retention_months_cap` (`chats_drop_partitions_before`);
3. warns when a catch-all partition holds rows.

The same daily run sweeps orphan chat files (see [Attachments](#attachments)).

## Settings

| Instance setting (`chats` category)   | Default | Caps                                                                 |
|---------------------------------------|---------|----------------------------------------------------------------------|
| `group.max_members_cap`               | 50      | `chats.group.max_members`                                            |
| `message.max_length_cap`              | 16000   | `chats.message.max_length`                                           |
| `message.max_files_cap`               | 50      | `chats.message.max_files`                                            |
| `events.retention_months_cap`         | 12      | `chats.events.retention_months`; older change log months are dropped |
| `private.master_password_entropy_cap` | 128     | `chats.private.master_password_min_entropy_bits`                     |

| Workspace setting                                | Default | Minimum |
|--------------------------------------------------|---------|---------|
| `chats.group.max_members`                        | 10      | 3       |
| `chats.message.max_length`                       | 4000    | 1       |
| `chats.message.max_files`                        | 10      | 0       |
| `chats.events.retention_months`                  | 3       | 1       |
| `chats.call.custom_backgrounds`                  | true    | —       |
| `chats.private.enabled`                          | true    | —       |
| `chats.private.recovery_enabled`                 | true    | —       |
| `chats.private.master_password_min_entropy_bits` | 75      | 1       |

`chats.private.master_password_min_entropy_bits` is the master password strength of key backups (see [e2ee](../e2ee/README.md#key-backups)), read through `MasterPasswordMinEntropy`: devices check it, since the server never sees that password. Its default is the instance's default strong login password, stricter than the minimum for login passwords.

## Errors

| Error                         | Condition                                                                                                                          |
|-------------------------------|------------------------------------------------------------------------------------------------------------------------------------|
| `ErrNoSuchChat`               | Unknown chat, or one the actor cannot see                                                                                          |
| `ErrNotMember`                | The actor (or the target) is not a member                                                                                          |
| `ErrForbidden`                | The actor's role does not allow it                                                                                                 |
| `ErrBanned`                   | A banned user joins or is added                                                                                                    |
| `ErrInvalidName`              | Missing channel name, or longer than 80 characters                                                                                 |
| `ErrInvalidDescription`       | Description longer than 1024 characters                                                                                            |
| `ErrNameUsed`                 | Another channel of the workspace has the name                                                                                      |
| `ErrNotWorkspaceMember`       | Adding someone outside the workspace                                                                                               |
| `ErrGroupSize`                | A group below 3 people or above the workspace limit                                                                                |
| `ErrLastAdmin`                | The last admin of a channel with other members leaves or loses the role                                                            |
| `ErrReadOnly`                 | Changing an archived chat (other than unarchiving it)                                                                              |
| `ErrBotOnlySends`             | Writing to, or calling, a bot that only sends messages                                                                             |
| `ErrActionsNotAllowed`        | Actions on a message that is not a bot's, or is encrypted                                                                          |
| `ErrDimmedNotAllowed`         | Dimming a message that is not a bot's, or that is a poll or encrypted                                                              |
| `InvalidActionsError`         | Actions that break the rules, or open what the bot does not see (`Problems`)                                                       |
| `ErrNoSuchAction`             | Using an action the message does not have, or that is not a callback                                                               |
| `ErrActionOver`               | Using an action that expired, or works once and was used                                                                           |
| `ErrActionUnheard`            | Using an action, or a form, whose bot does not hear of it or left the chat                                                         |
| `ErrNotEditable`              | A change the chat kind does not allow                                                                                              |
| `ErrPrivateUnavailable`       | Creating a private chat (any direct chat or group) in a workspace that does not allow them, or using one while they are turned off |
| `ErrNoIdentity`               | Creating a private chat without an end-to-end encryption identity                                                                  |
| `ErrEncryptedOnly`            | Plaintext content in a private chat: a body, voice metadata, a poll, a reaction, or a file not declared as encrypted               |
| `ErrNotPrivate`               | Encrypted content or MLS data outside a private chat                                                                               |
| `ErrInvalidCiphertext`        | An encrypted message without ciphertext, epoch or generation, or a too large one                                                   |
| `ErrInvalidEpoch`             | An encrypted message at an epoch ahead of the chat's group, in its current generation                                              |
| `ErrEpochConflict`            | A commit at another epoch than the chat's                                                                                          |
| `ErrGenerationConflict`       | A commit or an encrypted message for another generation than the chat's group: it restarted                                        |
| `ErrInvalidMLSMessage`        | An empty or too large (1 MiB) commit or welcome, or more than 500 welcomes                                                         |
| `ErrInvalidMLSDevice`         | A device that is not the actor's, a revoked one, or a welcome for a device of someone not in the chat                              |
| `ErrNoSuchWelcome`            | A welcome the device does not have                                                                                                 |
| `ErrInvalidVisibility`        | A visibility the kind does not allow, or a change to or from private                                                               |
| `ErrNoSuchMessage`            | Unknown message, or one of another chat                                                                                            |
| `ErrInvalidMessageID`         | A message id that is not a UUIDv7 generated within 5 minutes of now                                                                |
| `ErrMessageIDUsed`            | Another message has the id                                                                                                         |
| `ErrEmptyMessage`             | A blank body                                                                                                                       |
| `ErrMessageTooLong`           | A body longer than `chats.message.max_length`                                                                                      |
| `ErrInvalidThread`            | A thread root that is a reply, a system or a deleted message                                                                       |
| `ErrInvalidReplyTo`           | Quoting a message of another chat                                                                                                  |
| `ErrMessageDeleted`           | Editing or reacting to a deleted message                                                                                           |
| `ErrQuota`                    | The workspace reached the message limit of its quota                                                                               |
| `ErrTooManyPins`              | A 101st pinned message                                                                                                             |
| `ErrInvalidPoll`              | A poll with fewer than 2 or more than 20 options, empty or duplicate options, a past closing date, or attachments                  |
| `ErrNotPoll`                  | Voting on or closing a message that is not a poll                                                                                  |
| `ErrPollClosed`               | Voting on a closed poll                                                                                                            |
| `ErrFixedOptions`             | Adding an option to a poll whose author did not open its options                                                                   |
| `ErrInvalidPollOption`        | An added option empty, too long or already there, or a poll with 20 options                                                        |
| `ErrInvalidVote`              | No option on `PUT`, an option out of range or repeated, several on a single-choice poll                                            |
| `ErrNoSuchCall`               | A call that is not one of the chat's                                                                                               |
| `ErrCallEnded`                | Joining a call that ended                                                                                                          |
| `ErrCallQuota`                | Starting or joining a call once the workspace used up the monthly call hours of its quota                                          |
| `ErrCallFull`                 | Joining a call with as many people as the workspace and its plan allow, or with a 4th device of a guest                            |
| `ErrNotCallStarter`           | Inviting guests to a call someone else started                                                                                     |
| `ErrNotPublicChannel`         | Guests in the call of another chat than a public channel open to messages                                                          |
| `ErrNobodyInCall`             | A guest joining a call before any member                                                                                           |
| `ErrBotAlreadyInCall`         | Inviting a bot to a call that has one, invited or in it                                                                            |
| `ErrBotCannotJoinCalls`       | Inviting a member who is not a bot that joins calls now                                                                            |
| `ErrBotNotAllowedInCall`      | A bot in the call of a direct chat, a group or a private chat                                                                      |
| `ErrNotBotManager`            | Someone else than who started the call, or created its event, inviting its bot or removing it                                      |
| `ErrNoSuchBot`                | A bot that was never in the call                                                                                                   |
| `ErrBotGone`                  | A bot that left the call, or whose call ended                                                                                      |
| `ErrBotInvitationExpired`     | A bot joining more than 1 minute after its invitation                                                                              |
| `ErrBotTextsChanged`          | A bot joining again with another reason or privacy link                                                                            |
| `InvalidBotTextsError`        | A reason or a privacy link missing in `en_US`, too long or malformed                                                               |
| `ErrNotInCall`                | Reading or giving consents without being in the call                                                                               |
| `ErrInvalidBotAnswer`         | An answer other than `accepted` or `refused`                                                                                       |
| `ErrInvalidDevice`            | A missing device identifier, longer than 64 characters, or with others than ASCII letters, digits and `-_.:`                       |
| `ErrInvalidCallKind`          | A call kind other than `audio` or `video`                                                                                          |
| `ErrInvalidEmailMode`         | An email mode other than `batched`, `daily` or `off`                                                                               |
| `ErrInvalidQuery`             | A search without any word                                                                                                          |
| `ErrNoSuchTask`               | A task of another workspace, or one the actor cannot see                                                                           |
| `ErrNoSuchFile`               | A chat file the actor may not read                                                                                                 |
| `ErrInvalidFile`              | Attaching a file that is not ready, not the sender's, of another chat or already attached                                          |
| `ErrTooManyFiles`             | More attachments than `chats.message.max_files`                                                                                    |
| `ErrFilesFixed`               | Changing the files of a voice message or an encrypted one                                                                          |
| `ErrInvalidVoice`             | A voice message that is not one audio file, or out of bounds                                                                       |
| `ErrInvalidEmoji`             | A reaction that is neither one emoji nor `:shortcode:` of a custom emoji of the workspace, not deleted                             |
| `ErrTooManyReactions`         | A 51st distinct emoji on a message                                                                                                 |
| `ErrNotFollowing`             | Marking read a thread the actor does not follow                                                                                    |
| `ErrEventsExpired`            | Catching up from beyond the workspace's sync window                                                                                |
| `ErrBackgroundsDisabled`      | The workspace does not allow custom call backgrounds                                                                               |
| `ErrNoSuchBackground`         | Unknown background, or another person's private one                                                                                |
| `ErrInvalidBackground`        | Not a ready JPEG, PNG or WebP image of up to 10 MB its uploader registered as a background, or already one                         |
| `ErrTooManyBackgrounds`       | Adding a background past 5 per person                                                                                              |
| `ErrTooManySharedBackgrounds` | Sharing past 3 per person or 50 per workspace                                                                                      |

## Usage

`MessagesCount` (the workspace's messages, cached for `MessageCountTTL`) and `CallTimeUsed` (its call time this calendar month, UTC, calls going on included) give what a workspace uses of the messages and call hours quotas of its [plan](../plans/README.md), counted as the quota checks count them.

## Metrics

Declared in [metrics.go](metrics.go) (`bp_chats_<category>_...`). Messages are counted once committed, not when a request repeats a message already sent.

| Metric                      | Type      | Labels              | Description                                                                                                                                                                       |
|-----------------------------|-----------|---------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `messages_sent_total`       | counter   | `kind`, `chat_kind` | Messages sent, by `kind` (`text`, `poll`, `voice`, `files` or `encrypted`) and `chat_kind` (`direct`, `group`, `channel` or `topic`)                                              |
| `messages_edited_total`     | counter   |                     | Messages edited, encrypted ones included                                                                                                                                          |
| `messages_actions_total`    | counter   |                     | Callbacks of bots' messages used                                                                                                                                                  |
| `messages_deleted_total`    | counter   |                     | Messages deleted                                                                                                                                                                  |
| `messages_reactions_total`  | counter   | `action`            | Reactions: `added` or `removed`                                                                                                                                                   |
| `forms_opened_total`        | counter   |                     | Forms opened                                                                                                                                                                      |
| `forms_submissions_total`   | counter   | `result`            | Forms submitted: `sent` to the integration, or `refused` (rules broken)                                                                                                           |
| `forms_answers_total`       | counter   | `result`            | Answers of integrations taken: `form`, `errors` or `done`                                                                                                                         |
| `forms_timeouts_total`      | counter   |                     | Forms whose integration did not answer within 60 s                                                                                                                                |
| `chats_created_total`       | counter   | `kind`              | Chats created: `direct`, `group`, `channel` or `topic`                                                                                                                            |
| `calls_started_total`       | counter   |                     | Calls started                                                                                                                                                                     |
| `calls_ended_total`         | counter   | `reason`            | Calls ended: `empty`, `missed`, `declined`, `expired`, `initiator`, `admin` or `quota`; counted once committed (right away in a caller's transaction, such as a broker handler's) |
| `calls_duration_seconds`    | histogram |                     | How long calls lasted, from their start to their end                                                                                                                              |
| `calls_active`              | gaugefunc |                     | Calls going on, read from the database once a second at most; the same on every instance, read it with `max()`                                                                    |
| `mls_commits_total`         | counter   | `result`            | MLS commits posted to private chats: `accepted`, `epoch_conflict` (another commit took the epoch), `generation_conflict` (the group restarted) or `refused` (any other refusal)   |
| `mls_restarts_total`        | counter   | `reason`            | MLS groups restarted in a new generation, no active member being left: `identity_changed`, `member_left` or `stuck` (found stuck at startup); counted once committed              |
| `emails_digests_sent_total` | counter   | `mode`              | Chat digest emails queued: `batched` or `daily`                                                                                                                                   |

## Dependencies

| Dependency                                            | Description                                                                                          |
|-------------------------------------------------------|------------------------------------------------------------------------------------------------------|
| [`Settings`](../settings/README.md)                   | Instance caps                                                                                        |
| [`WorkspaceSettings`](../workspacesettings/README.md) | Workspace limits, and the language of the default channel                                            |
| [`Workspaces`](../workspaces/README.md)               | Workspace membership checks, plan assignment                                                         |
| [`Broker`](../broker/README.md)                       | Chat events, delivery handler                                                                        |
| [`IntegrationEvents`](../integrationevents/README.md) | Messages (never encrypted ones), members and mentions, told to the workspace's integrations          |
| [`Realtime`](../realtime/README.md)                   | Delivery to sockets, relay, typing frames, forms that changed                                        |
| [`Plans`](../plans/README.md)                         | Message quota                                                                                        |
| [`Files`](../files/README.md)                         | Deleting the files of deleted chats                                                                  |
| [`CallBots`](../integrations/README.md#bots)          | Which members are bots that join calls, and the integration of a bot (the integrations' `Directory`) |
| [`Documents`](../documents/README.md)                 | The description of the task a bot is told of, and the pages the actions open and the forms pick      |
| [`Notifications`](../notifications/README.md)         | Bots that did not join, to who invited them                                                          |
| [`Projects`](../projects/README.md)                   | Tasks and projects of topics, and those picked in forms                                              |
| [`Mailing`](../mailing/README.md)                     | Chat notification emails                                                                             |
| [`Users`](../users/README.md)                         | Recipients and display names of emails                                                               |
| [`AdminLogs`](../adminlogs/README.md)                 | Workspace admin actions                                                                              |
| [`db.Handler`](../db/README.md)                       | Database access                                                                                      |

## fx integration

```go
fx.New(
    chats.Module,
    // ...
)
```

The module starts the event delivery, topic sync and typing handlers and the partitions, email and call jobs; the server loads it in server mode only.
