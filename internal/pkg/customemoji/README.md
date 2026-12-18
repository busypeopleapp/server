# customemoji

Custom emoji of a workspace: images added under a shortcode, which members write `:shortcode:`. Served over REST by the [workspaces resource](../rest/resources/workspaces/README.md#custom-emoji), listed by the [MCP](../mcp/README.md) `list_emoji` tool.

## Overview

An emoji is a shortcode and an image, only ever **added** or **deleted**: never renamed, its image never replaced. A shortcode is the stable reference to an emoji wherever it is written.

- **Shortcode:** 2 to 32 lowercase letters, digits, `_` or `-` (`ValidShortcode`), unique in the workspace, and not the shortcode of a standard emoji (`StandardShortcode`, see below).
- **Image:** stored by [files](../files/README.md#custom-emoji) (`CreateEmoji`): a square, non-animated JPEG, PNG, WebP or GIF, 32 to 512 pixels, 256 KiB at most, re-encoded at 128 pixels at most. It counts against the workspace's storage quota.
- **Reactions:** members react with an emoji as `:shortcode:`, on chat messages and comments ([chats](../chats/README.md#reactions), [documents](../documents/README.md#reactions)), like with a Unicode emoji.
- **Rich text:** pages, comments and descriptions hold an emoji as a `customEmoji` node, written and read as `:shortcode:` in Markdown ([documents](../documents/README.md#custom-emoji)); exports draw its image. Chat messages keep `:shortcode:` as text, which clients draw.
- **Deletion:** the emoji becomes a tombstone (`deleted_at`, `deleted_by`, no file), every reaction with it is removed in the same transaction, and its image is deleted. Its shortcode is **retired for good** in the workspace: no later emoji takes it, so a `:shortcode:` written before never changes meaning.

The emoji are in the `workspaces_emoji` table, deleted ones included. Deleting the workspace takes them with it; its purge deletes their images first ([workspacepurge](../workspacepurge/README.md)). A member's export lists the emoji they added (`emoji.json`, their images under `files/`, [exports](../exports/README.md)); their erasure keeps them, without them as who added or deleted them ([erasures](../erasures/README.md)).

## Who manages them

| Who              | Add                                          | Delete                                                            |
|------------------|----------------------------------------------|-------------------------------------------------------------------|
| Workspace admins | always                                       | any emoji; the member who added it is notified                    |
| Members          | while `workspace.custom_emoji_members` is on | the ones they added, while `workspace.custom_emoji_members` is on |

`workspace.custom_emoji_members` (`MembersManage`) is a bool setting of the general category of [workspacesettings](../workspacesettings/README.md), off by default.

## Handler

| Method   | Description                                                                                                                                                                                                                                                                                                                                     |
|----------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `List`   | The emoji of a workspace, by shortcode, deleted ones left out                                                                                                                                                                                                                                                                                   |
| `Add`    | Stores an image as a new emoji under a shortcode. `ErrInvalidShortcode`, `ErrStandardShortcode`, `ErrNotAllowed`, `ErrShortcodeTaken` (checked before storing the image, and by the insert), and the image errors of files (`*files.PictureError`, `files.ErrQuota`, `files.ErrNoStorage`); the image is deleted when recording the emoji fails |
| `Delete` | Deletes an emoji, keeping its shortcode retired, removes the reactions with it (chats' and comments' `RemoveEmojiReactions`, in its transaction), and deletes its image once committed. `ErrInvalidShortcode`, `ErrNoSuchEmoji` (deleted ones included), `ErrNotAllowed`                                                                        |

`ValidShortcode` checks the form of a shortcode, without its colons.

## Standard shortcodes

A custom emoji cannot take the shortcode of a standard emoji (`:smile:`, `:+1:`...): `:shortcode:` would then name two emoji. The standard shortcodes are those the web client knows, the English iamcal (Slack) shortcodes of [emojibase-data](https://emojibase.dev) (MIT licence), in every language: its picker, its `:` suggestions and its conversion of a typed `:shortcode:` use them alone.

`standard_shortcodes.txt`, embedded, lists those a custom emoji could have (2 to 32 characters, `a-z 0-9 _ -`; the others never clash), and the emojibase-data version they come from. `StandardShortcode` reads it. When the web client upgrades emojibase-data, write it again from the same version, and commit it:

```sh
./scripts/update_standard_emoji_shortcodes 18.0.0
```

An emoji added before its shortcode became standard stays: it is never renamed.

## Reactions

A reaction with a custom emoji is `:shortcode:`, checked by chats and documents against the live emoji of the workspace, which they lock `FOR SHARE` (`ShareLiveWorkspaceEmoji`) for the change. `Delete` locks the emoji `FOR UPDATE` first, so it waits for the reactions being added or removed, and they wait for it: once it commits, no reaction with the emoji is left, and none can be added.

## Events

`Add` and `Delete` publish a `WorkspaceEmojiChanged` on `ChannelChat`, routed by workspace, in their transaction: [realtime](../realtime/README.md#custom-emoji) sends it to the workspace's sockets as a `workspace.emoji` frame (`action` `added` or `deleted`, the shortcode, and the file, creator and date of an added one).

## Notifications

When a workspace admin deletes an emoji someone else added, that member is notified in the transaction of the deletion, the admin as its actor:

| Kind            | Data          | Email line                                 |
|-----------------|---------------|--------------------------------------------|
| `emoji.deleted` | `{shortcode}` | "{actor} deleted your emoji :{shortcode}:" |

The package registers its describer with [notifications](../notifications/README.md).

## Dependencies

| Dependency                                        | Description                                                  |
|---------------------------------------------------|--------------------------------------------------------------|
| [`Files`](../files/README.md)                     | `CreateEmoji`, `DeleteFiles`                                 |
| [`Workspaces`](../workspaces/README.md)           | `IsAdmin`                                                    |
| [`Settings`](../workspacesettings/README.md)      | `Bool`, for `workspace.custom_emoji_members`                 |
| [`Broker`](../broker/README.md)                   | `Publish`, the `WorkspaceEmojiChanged` messages              |
| [`Notifications`](../notifications/README.md)     | `Notify`, `RegisterDescriber`                                |
| [`Reactions`](../chats/README.md) (chats)         | `RemoveEmojiReactions`, from chat messages                   |
| [`Reactions`](../documents/README.md) (documents) | `RemoveEmojiReactions`, from the comments of pages and tasks |
| [`db.Handler`](../db/README.md)                   | The emoji, and the transactions of their changes             |
| `*zap.Logger`                                     | Structured logger                                            |

## fx integration

`Module` provides `*Instance` from `*files.Instance`, `*workspaces.Instance`, `*workspacesettings.Instance`, `*broker.Instance`, `*notifications.Instance`, `*chats.Instance` and `*documents.Instance`, and registers the describer (`fx.Invoke`). The setting is registered in `init`.
