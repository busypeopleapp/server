# viaapp

Marks the content written with an AI app: an OAuth client of the [MCP server](../mcp/README.md) (Claude, ChatGPT, Cursor...), acting as a member. The member stays the content's author; the app is how they wrote it.

## How a mark travels

1. The MCP server puts the app in the context of its **write** tools only (`WithMark`), with the app's name and logo URL. Read tools never carry one.
2. The packages that write content read it there (`Columns`) and store it next to the content, in two columns: the app's client (`*_via_app`) and its name (`*_via_app_name`).
3. They read it back (`FromColumns`) into their domain types, as a `*Mark`: nil when a member wrote the content in BusyPeople.
4. REST resources output it through [`viaapprest`](../rest/viaapprest/README.md), with the app's current logo.

A non-null name means the content came from an app. The name outlives the app; the client is NULL once the client is deleted (`ON DELETE SET NULL`).

## Mark

| Field     | Holds                                                                                                     |
|-----------|-----------------------------------------------------------------------------------------------------------|
| `App`     | The app's OAuth client; nil once it is deleted                                                            |
| `Name`    | The app's name when the content was written                                                               |
| `LogoURI` | The URL of the app's logo; only on the context's mark (and so in the live events built from it), else nil |

## Where content is marked

| Package                               | Columns                                         | Marks                                                                                         |
|---------------------------------------|-------------------------------------------------|-----------------------------------------------------------------------------------------------|
| [`projects`](../projects/README.md)   | tasks `created_*`, `updated_*`                  | Creation; every change (a change without a mark clears `updated_*`), the description included |
| [`projects`](../projects/README.md)   | projects_activities `via_app*`                  | Each activity                                                                                 |
| [`documents`](../documents/README.md) | documents `created_*`, `updated_*`              | Creation; each new version (a member's save clears `updated_*`)                               |
| [`documents`](../documents/README.md) | documents_versions, documents_blocks `via_app*` | Each version and each block revision                                                          |
| [`chats`](../chats/README.md)         | chats_messages `via_app*`                       | Each message, never an encrypted one                                                          |
| [`calendars`](../calendars/README.md) | calendars_events `created_*`, `updated_*`       | Creation; every change (invitation answers are not marked)                                    |

Showing the marks is up to the clients: the workspace setting `mcp.show_ai_content` (see [mcp](../mcp/README.md)) only tells them whether to.

## Dependencies

None: functions only.
