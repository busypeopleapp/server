# documents

The documents base of a workspace: pages in a folder tree, task and milestone descriptions, and their versioned, immutable block snapshots.

## Overview

A document belongs to a workspace and has a **profile**: `page` (the documents base), `task_description`, `milestone_description` or `comment`.

- **Pages** live in the folder tree: a home folder (`folder`, null for the root), a `rank` among its siblings, and links into other folders, to projects and to tasks. They have owners and can go to the trash.
- **Descriptions** belong to their task's or milestone's project (`project`, deleting the project deletes them) and stay out of the tree. The server creates them with their task or milestone (`CreateDescription`), without a name: only pages are named, and descriptions and comment bodies keep an empty `name`. Neither shows in `Search`, which finds pages only; tasks are searched by `projects.SearchTasks`.

A document's content lives in three related tables:

- `documents_versions` — append-only snapshots. Each save materializes a new row, with the member who saved it (`created_by`, the actor of `CreateVersion` or of the page's creation; null for the versions saved before it was recorded, once the member is deleted, or erased from the workspace by `AnonymizeDocumentsVersions`) and the AI app it came through (`via_app`).
- `documents_blocks` — immutable block rows (paragraph, heading, blockquote, ...). Once written, a block is never updated, but while a page is [written live](#live-writing).
- `documents_versions_blocks` — link table tying ordered blocks to a specific version.

This split mirrors ProseMirror's flat top-level model: each top-level node (`paragraph`, `heading`, `codeBlock`, ...) is one block row; inline content (text marks, links, etc.) lives inside the block's `content` JSONB column. Editing a document never mutates a previous version's blocks — every save creates fresh block rows and a new version that references them. Old versions stay readable forever (until the document itself is deleted).

## Handler

| Method                                                       | Description                                                                                                                                                                                                  |
|--------------------------------------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Create`                                                     | Create a page in a folder (or the root), last of it, owned by its creator, with its empty v1 (atomic). A page created in a project's folder is linked to the project. Emits `DocumentCreated`                |
| `CreateDescription`                                          | Create the empty description of a task or milestone of a project, out of the tree                                                                                                                            |
| `Get`                                                        | Fetch a document by id                                                                                                                                                                                       |
| `Update`                                                     | Rename a document (not while trashed or homed in an archived project)                                                                                                                                        |
| `Delete`                                                     | Delete a document for good. Cascades to versions, links and owners; blocks survive (FK is `RESTRICT`) for the cleanup ticker                                                                                 |
| `List`                                                       | Pages of a workspace, not trashed, by name, filtered by linked project or task, a to-do's task, or a partial name                                                                                            |
| `Move` / `MoveLink`                                          | Move a page to another home folder, or where a link shows in a folder, at a position among siblings                                                                                                          |
| `Trash` / `Restore`                                          | Move a page to the trash, or bring it back to its home folder (the root when that folder is gone)                                                                                                            |
| `LinkFolder` / `UnlinkFolder`                                | Link a page into other folders, like a symbolic link                                                                                                                                                         |
| `LinkProject` / `UnlinkProject`                              | Link a page to a project of the workspace (not archived), which links it into the project's folder                                                                                                           |
| `LinkTask` / `UnlinkTask`                                    | Link a page to a task                                                                                                                                                                                        |
| `Links` / `Owners`                                           | The folders, projects and tasks a page is linked to; its owners                                                                                                                                              |
| `AddOwner` / `RemoveOwner`                                   | Owners are active members; a page keeps at least one                                                                                                                                                         |
| `CreateFolder` / `GetFolder` / `RenameFolder` / `MoveFolder` | User folders (see [Folders](#folders))                                                                                                                                                                       |
| `TrashFolder` / `RestoreFolder`                              | Move a folder, its subfolders and the pages homed in them to the trash, or bring them back                                                                                                                   |
| `Children` / `Path`                                          | One level of the tree (folders, pages homed in or linked into it); a folder's ancestors                                                                                                                      |
| `SyncProjectFolder` / `DropProjectFolder`                    | Keep the project folders in sync (see [Project folders](#project-folders))                                                                                                                                   |
| `SyncIntegrationFolder` / `BotFolder`                        | Keep an integration's folder in sync; the folder of the integration a bot is (see [Integration folders](#integration-folders))                                                                               |
| `CreateVersion`                                              | Append a new immutable snapshot and mark the document updated (`updated_at`). Inserts blocks, the version row, and the join rows in one transaction. Emits `DocumentVersionCreated` and an `update` activity |
| `GetVersion` / `GetVersionBlocks` / `ListVersions`           | Versions and their blocks                                                                                                                                                                                    |
| `PageVersion` / `UpdatePage`                                 | A page's latest version and blocks; rename it and save new content on the version a change was made on, in one transaction (see [Page edits](#page-edits))                                                   |
| `MarkdownBlocks` / `SaveMarkdown` / `ContentMarkdown`        | Markdown of the API: convert it, save a page or description version from it, render blocks in it (see [Page edits](#page-edits))                                                                             |
| `SaveLive` / `LiveWriting` / `EndExpiredLiveWritings`        | Save a page an integration writes every few seconds, tell whether one is, end those left (see [Live writing](#live-writing))                                                                                 |
| `CleanupBlocksOnce`                                          | One-shot sweep of orphaned block rows. Run by the in-package cleaner ticker on `OnStart`; exported so tests / ops can drive a single sweep without the ticker                                                |
| `FolderLevels` / `DocumentLevels`                            | A viewer's level on folders and documents (see [Access](#access))                                                                                                                                            |
| `AccessDocument` / `AccessFolder`                            | A document or folder the viewer may act on at a level, with that level (see [Access checks](#access-checks))                                                                                                 |
| `DocumentAccess` / `FolderAccess`                            | The access list of a page or a folder: its entries, and those it inherits                                                                                                                                    |
| `SetDocumentAccess` / `SetFolderAccess`                      | Replace the entries users set on a page or a folder, and whether it is restricted                                                                                                                            |
| `RequireEnabled`                                             | `ErrDisabled` unless the workspace has the documents base (see [Enabling](#enabling))                                                                                                                        |
| `CountInWorkspace`                                           | Pages of a workspace, as the documents quota of its plan counts them                                                                                                                                         |

`ParseProseMirror` and `BuildProseMirror` split a ProseMirror doc into blocks, and reassemble it from a version's blocks.

## Folders

Folders nest at most `MaxFolderDepth` (10) deep. A folder's name is unique among its siblings, whatever its case (trashed ones aside). Folders, the pages homed in a folder and the pages linked into it share one order: their `rank`, a fractional rank ([`ranks`](../../../pkg/ranks/README.md)) compared byte by byte, so an item placed `After` and `Before` two siblings never renumbers the others.

Nothing changes in the trash, and nothing in the folder of an archived project or below it: those are read-only (`projects.ErrProjectArchived`).

## Project folders

Every workspace has a `/projects` folder (system `projects`) holding one folder per project (system `project`). Users cannot rename, move or trash them, nor create anything directly in `/projects`. The package follows the project events (handler `documents_project_folders`, normal channel):

| Event            | Effect                                                                                                                          |
|------------------|---------------------------------------------------------------------------------------------------------------------------------|
| `ProjectCreated` | Creates the project's folder (and `/projects` when missing)                                                                     |
| `ProjectUpdated` | Renames the folder after the project                                                                                            |
| `ProjectDeleted` | Moves the pages homed in its folder (and subfolders) to the trash, then deletes the folder; pages homed elsewhere lose the link |

Linking a page to a project links it into the project's folder; a page created there is linked to the project. A page's link to its own home folder is never kept: the home holds it.

## Integration folders

A workspace with an integration that writes pages (scope `pages:write`) has an `/integrations` folder (system `integrations`, last at the root when created), holding one folder per such integration (system `integration`, with its `integration`). Users cannot rename, move or trash them, nor create anything directly in `/integrations`; the bot and the workspace admins create pages and folders in an integration's folder. The names of integrations' folders may repeat, and a workspace may have an "integrations" folder of its own at the root.

[integrations](../integrations/README.md) calls `SyncIntegrationFolder` in the transaction of each change of an integration: the folder is created when it gets the scope, and renamed after the integration. It stays when the integration is removed, with its pages, and is found back when it is added again. `BotFolder` returns the folder of a bot (`ErrNoIntegrationFolder` without one).

## Access

Folders and pages carry access entries (`documents_acl`): a **principal** and a **level**.

- Principals: a user, a group, a project's members or admins, a chat's participants, the workspace's members or admins. A user, group, project or chat that goes away takes its entries with it.
- Levels, each including the ones before: `view`, `comment`, `edit` (content, name, adding to a folder), `manage` (moving, trashing, restoring, links to projects, owners, access).
- Sources: `direct` (set by users, replaced by `SetDocumentAccess` / `SetFolderAccess`, at most `MaxAccessEntries`), `system` (a project's or an integration's folder's, which stay) and `project_link` (from a link to a project, which go with it).

A viewer's level (`FolderLevels`, `DocumentLevels`, the `Viewer` filter of `List`):

1. A workspace admin manages everything; so do a page's owners.
2. Otherwise, the highest level among the item's entries that match the viewer and, unless it is `restricted`, its parent's level (a page's home folder; a page at the root inherits nothing).
3. `/projects` is restricted, with no entries: the members of any project view it. A project's folder is restricted too, with two system entries: its members edit it, its admins manage it. Project admins add entries to it, but it stays restricted.
4. `/integrations` is restricted, with no entries: the workspace admins only. An integration's folder is restricted too, with one system entry: its bot manages it. Entries may be added to it, but it stays restricted; the bot shares its pages and subfolders like anyone who manages them.
5. A task or milestone description follows its project: its members edit it, every member views it unless the project is private.

Defaults: a folder at the root gets "workspace members: view", and its creator "manage" (any folder); a page at the root gets "workspace members: view"; one created in a folder inherits. Linking a page to a project adds "project members: view"; unlinking removes it. A link into a folder grants nothing.

The levels are resolved per call: the viewer's groups, projects and chats, and every folder of the workspace with its entries, are read once per call.

### Access checks

The checks every caller applies (the REST layer, MCP tools) live in [`access_rules.go`](access_rules.go):

- `AccessDocument(ctx, workspace, viewer, id, minLevel)` returns a document of the workspace with the viewer's level, when it is at least `minLevel`. A page needs the documents base (`ErrDisabled`); a description of an archived project cannot change past commenting (`projects.ErrProjectArchived`); a description whose project is gone is missing.
- `AccessDocumentInTx(ctx, tx, workspace, viewer, id, minLevel)` is the same check, read in a transaction on the primary: a caller reacting to a change in its transaction (the [integrations](../integrations/README.md) events) sees an object created a moment ago, which the read replica may not have yet.
- `AccessFolder(ctx, workspace, viewer, folder, minLevel)` does the same for a folder (null: the root, where everyone adds, at `edit`), with the documents base.
- Below `view` an item is hidden, and reported missing (`ErrNoSuchDocument`, `ErrNoSuchFolder`); above, a level too low for the action is `ErrForbidden`.

They are built from pure rules the REST layer composes with its own lookups, to read the caller's admin flag only once the item is found: `RequireInWorkspace(document, workspace)`, `RequireLevel(level, minLevel, hidden)` and `NeedsOpenProject(document, minLevel)`.

## Enabling

The documents base (workspace documents, folders and pages) is a plan feature, `documents` (`PlanFeature`), and a workspace setting, `documents.enabled` (`WorkspaceEnabled`, on by default, in the `documents` category of [workspace settings](../workspacesettings/README.md)). The setting reads as off when the workspace's plan leaves the feature out.

`RequireEnabled(ctx, workspace)` returns `ErrDisabled` when it is off. The documents routes, `AccessDocument` (for pages) and `AccessFolder` check it; nothing is deleted, and documents come back when it is turned on again. Task and milestone descriptions do not need it: they keep working, as before the documents base.

## Plan features and limits

Each documents feature is a workspace setting (on by default) gated by a plan feature: a plan leaving it out turns it off (see [plans](../plans/README.md)). `Allowed` returns `ErrNotAllowed` when it is off; the REST routes answer `403 PlanLimit`.

| Workspace setting     | Plan feature          | Gates                                        |
|-----------------------|-----------------------|----------------------------------------------|
| `documents.coediting` | `documents_coediting` | Sending co-editing steps and snapshots       |
| `documents.comments`  | `documents_comments`  | Opening threads and replying                 |
| `documents.approvals` | `documents_approvals` | Deciding on page versions                    |
| `documents.templates` | `documents_templates` | Flagging templates, creating pages from them |
| `documents.imports`   | `documents_imports`   | Importing pages                              |
| `documents.exports`   | `documents_exports`   | Exporting documents                          |

Two limits cap int settings (`Limit` reads them), by the plan limit and an instance cap:

| Workspace setting         | Default | Min | Plan limit            | Instance cap                          | Meaning                                         |
|---------------------------|---------|-----|-----------------------|---------------------------------------|-------------------------------------------------|
| `documents.versions_kept` | 1000    | 10  | `documents_versions`  | `documents.versions_kept_cap` (10000) | Versions a document keeps                       |
| `documents.export_max_mb` | 50      | 1   | `documents_export_mb` | `documents.export_max_mb_cap` (100)   | Largest export, in MiB (`403 PlanQuota` beyond) |

Every hour, after the trash purge, `PruneVersions` (lock `documents.versions`) deletes the oldest versions of documents keeping more than their workspace allows, never the co-editing snapshot nor anything after it; the blocks they alone held go with the orphan-blocks sweep.

## Versioning model

### Version numbers

Versions are numbered with a per-document `INTEGER` starting at 1. `CreateVersion` takes `SELECT ... FOR UPDATE` on the parent `documents` row before computing `MAX(version) + 1`, so concurrent writers serialize cleanly. The unique `(document, version)` constraint is a belt-and-braces guard against the lock being skipped.

### Block immutability

Blocks are append-only by design — editing a document creates new block rows, never `UPDATE`s existing ones. Old versions remain reconstructible bit-for-bit because their block rows are still there, referenced by `documents_versions_blocks` even after subsequent saves materialize new rows.

Unchanged blocks across versions ARE shared: when `CreateVersion` sees that a supplied block id matches a previous-version block id and the block is unchanged, it links the existing row to the new version rather than inserting a fresh one. Only edits / additions cost a new row.

The one exception is a page [written live](#live-writing): the blocks only the version being written holds change in place.

A block is unchanged only when both its Markdown rendition and its JSON content are equal to the previous row's. The JSON comparison is canonical: key order and whitespace do not matter (stored content comes back from JSONB, which reorders keys), and `attrs.busypeople.id` is ignored. Checking the JSON as well as the Markdown means an edit to an attr the Markdown does not render, such as an image's `displayWidth` or a paragraph's alignment, is stored like any other edit.

The trade-off is storage: a document edited 100 times where every save touches every block accumulates 100 generations of block rows. The in-package **orphan-blocks cleaner** sweeps them out on a one-hour ticker — see [`CleanupBlocksOnce`](blocks_cleaner.go). It deletes every `documents_blocks` row that no longer appears in any `documents_versions_blocks` join row AND was created more than the cleaner's grace period ago (one hour, defense-in-depth against any future code path that inserts blocks outside the `CreateVersion` transaction; PG's READ COMMITTED isolation already hides in-flight transactions from the sweep). The FK from `documents_versions_blocks.block_id` is `RESTRICT`, so the cleaner is fail-safe — a still-referenced row blocks the DELETE rather than orphaning a version.

### Block identity (`busypeople.id`)

Every top-level block carries a stable identity exposed inside its ProseMirror JSON under `attrs["busypeople.id"]` — see [`BlockIDAttr`](block.go). The value MUST be a **UUIDv7** string; any other version is rejected at the REST layer with a 422.

- **On write**: the client SHOULD send the `attrs.busypeople.id` it received from the last read. Omitting the attr makes the server assign a fresh UUIDv7 (and inject it into the stored content). Sending an id that does not appear in the previous version is treated as a new block; its id is kept verbatim.
- **On read**: `GetVersionBlocks` guarantees every block surfaces with its `documents_blocks.id` injected into `attrs.busypeople.id`, even for legacy rows whose stored content predates the id-aware write path. The injection is idempotent — if the stored content already carries the right id, the bytes are returned verbatim.

### Diff column

`documents_versions.diff` is JSONB UX/audit metadata describing what changed in this version relative to the previous one. It is **never authoritative**: the join table + block rows are the source of truth. Consumers that disagree with what they see in the diff should defer to `GetVersionBlocks` instead.

The shape is `{ <block_id>: { "action": "...", "from": "...", "to": "..." } }` where each key is the block's UUIDv7 and each value is a per-block payload. `from` / `to` are the Markdown rendition of the block (same derivation as the `text_content` column — see [`BlockMarkdown`](markdown.go)):

| `action` | `from`                    | `to`                 | Storage effect                           |
|----------|---------------------------|----------------------|------------------------------------------|
| `create` | (omitted)                 | new block's Markdown | New row inserted.                        |
| `update` | previous block's Markdown | new block's Markdown | New row inserted (new id; old row kept). |
| `delete` | previous block's Markdown | (omitted)            | Old row kept, no link.                   |

Unchanged blocks emit no entry — they don't appear in the diff at all. `from` / `to` are always strings when present (an edit to an empty paragraph surfaces as `"to": ""`, not omitted). An `update` whose change is invisible in Markdown (an image resized through `displayWidth`, for instance) carries equal `from` and `to`: the entry records that the block changed, not how.

For v1 (the empty initial version created by `Create`), the diff is `{}` — no prior state to diff against. A v2+ save where nothing changed also produces `{}`.

## Block types

A version stores one row per **top-level** node of the ProseMirror doc; nested nodes (list items, table rows, cells, columns...) live in their block's JSON. The row types (`document_block_type`) are the top-level nodes of the [schema](#schema): `paragraph`, `heading`, `blockquote`, `bulletList`, `orderedList`, `codeBlock`, `horizontalRule`, `image`, `attachment`, `table`, `callout`, `details`, `columns`, `taskList`, `tableOfContents`, `mathBlock`, `diagram`, `messageQuote`, `eventCard`, `pageLink`, `widget` (`listItem` and `hardBreak` remain in the enum for older rows; the schema no longer allows them at the top).

## Schema

`CreateVersion` checks the whole content against the document's profile ([`CheckBlocks`](check.go), schema in [schema.go](schema.go)), at any depth, before anything is stored: node and mark types, what each node holds, and every attribute (type, values, lengths; unknown attributes are refused, missing optional ones read as null). A failure is a [`*ContentError`](prosemirror.go) (`ErrInvalidContent`) naming the problem (`unknown_node`, `not_allowed`, `invalid_children`, `invalid_attr`, `invalid_text`, `invalid_id`...), the value at fault, and the path of the node, as `doc.content[3].content[0]`.

| Profile                                     | Allows                                                                                                                                                                                                 |
|---------------------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `comment`                                   | `paragraph`, `hardBreak`, lists, `blockquote`, `codeBlock`, `image`, `mention`, `dateMention`, `customEmoji`; marks `bold`, `italic`, `strike`, `underline`, `code`, `highlight`, `link`               |
| `task_description`, `milestone_description` | Also `heading`, `horizontalRule`, `attachment`, `table`, `callout`, `details`, `columns`, `taskList`, `tableOfContents`, `mathBlock`, `mathInline`, `diagram`, `messageQuote`, `eventCard`, `pageLink` |
| `page`                                      | Also `widget`, and the `comment` mark                                                                                                                                                                  |

- **What nodes hold:** `doc`, `blockquote`, `callout`, cells, `column`, `detailsContent` one block or more; lists their items; an item (`listItem`, `taskItem`) a paragraph then blocks; `table` rows of `tableHeader`/`tableCell`; `columns` 2 to 4 `column`; `details` a `detailsSummary` then a `detailsContent`; `paragraph`, `heading`, `detailsSummary` text and inline nodes; `codeBlock` text without marks; the others nothing.
- **Marks:** `code` excludes the others but `comment`; a mark appears once on a text. `link` takes an `http(s):`, `mailto:` or `tel:` `href` (up to 2,048 characters), and Tiptap's `target` (`_blank`), `rel`, `class` (null) and `title` (500).
- **Attributes** follow the agreed schema: heading `level` 1–3, ordered list `start` ≥ 1 (and Tiptap's marker `type`), callout `variant` and `emoji` (16 UTF-16 units), column `width` (0–1), table `borders` (`all`, `outer`, `rows`, `none`), cells' `colspan`, `rowspan`, `colwidth`, `align` (`left`, `center`, `right`) and `background` (the highlight palette), to-do `checked` and `task`, `maxLevel`, `latex` (10,000; 2,000 inline), Mermaid `source` (20,000), an optional `title` (500) and `description` (2,000) on code blocks, math blocks, tables, diagrams and widgets, embeds' ids, `occurrence` (RFC 3339), `pageLink.document`, widget `kind`, `target`, `config` (an object), mention `kind` (`member`, `group`, `page`, `task`, `project`) and `id`, date mention `date` (`YYYY-MM-DD`), `time` (`HH:MM`) and IANA `zone`, image `alt` (500) and `title`, attachment `display` (`card`, `preview`). Ids are lowercase UUIDs. A code block's `language` is checked for its form only.
- **Private chats:** a `messageQuote` of a private (end-to-end encrypted) chat, named by its `chat` or by its `message`, is refused on save (`private_message`, the quoted message as value): their messages never leave the chat. Private chats cannot become public, so the check holds for good.
- **Widgets:** a widget stores a reference (`target`, a project for `project.*` kinds, a task for `task.*`) and settings (`config`), never data, checked against its kind ([widgets.go](widgets.go)): `project.card`, `task.card`, `task.progress` take none; `project.progress` `by` (`tasks`, `milestones`); `project.taskCounts` a `filter` and `groupBy` (`status`, `assignee`, `milestone`, required); `project.taskList` and `task.taskList` a `filter`, `order` (`created`, `name`, `assignee`, `due_date`, `done_at`, `position`), `orderDesc`, `limit` (1–50) and `columns` (distinct among `status`, `assignee`, `due`, `labels`, `tags`, `milestone`; `tags` is the former name of `labels`). A filter mirrors the query of GET /projects/{id}/tasks: `status`, `assignee`, `milestone` (up to 50 ids each), `labels` (a label filter expression, checked to parse), `tag` (up to 50 ids: the tag filter widgets saved before labels, whose ids are now values of the project's `tag` category; the web turns it into `labels` when the widget is edited), `sprint` (up to 50 numbers or `current`), `assigned`, `due` (`{after, before}` dates, or `none`), `completed` (`hide`, `show`, `only`). Unknown keys are refused.
- **Block ids:** every block node and list or to-do item carries `busypeople.id`. A missing one, or one already used in the version, gets a fresh UUIDv7 (the first use keeps it); the stored content carries the new ids. An edited block gets a new id on each save, which the save does not return: a client that does not reload, or co-edits seeing only steps, keeps sending the old one. A top-level block sent with an id that a block of the previous version replaced, within 100 edits (`documents_blocks_lineage`), takes that block's id, so the save reads as an edit of it and its history goes on. Block rows are shared by all documents, so a top-level block still new to the page whose id another block already has (pasted from another page, back from an undo) gets a fresh id.

`text_content` is the **Markdown** rendition of the block, derived from the block's JSON content via [`BlockMarkdown`](markdown.go) at insert time. Marks: `**bold**`, `_italic_`, `` `code` ``, `~~strike~~`, `<u>underline</u>`, `==highlight==`, `[text](href)`; comment threads have no syntax. Blocks: headings `#`..., lists `- ` / `1. `, to-dos `- [ ]` / `- [x]`, blockquotes `> `, code and Mermaid diagrams fenced, math `$$...$$` (`$...$` inline), GFM tables (the first row as header, a cell's blocks joined with `<br>`), callouts as alerts (`> [!TIP] 💡`), toggles as `<details><summary>` (the blocks of quotes, callouts and toggles separated by blank lines), columns one after the other, `[TOC]`. A block's title comes in bold before it and its description after (code, math, tables, diagrams, widgets). What a node references is a link under its kind's scheme: `![alt](file:<id>)`, `[name](file:<id>)`, `[@member](member:<id>)`, `[#page](page:<id>)`, `[$task](task:<id>)`, `[%project](project:<id>)`, `[message](message:<id>)`, `[event](event:<id>[/<occurrence>])`, `[project.card](project:<id>)`; date mentions read `2026-12-01 09:30 Europe/Paris`. These short links stay in `text_content` and diffs; the Markdown export writes full ones with `BlockMarkdownLinks` and a `LinkBase` (`Instance.LinkBase`): `x-busypeople:<kind>:<instance domain>:<workspace id>:<id>`, e.g. `[message](x-busypeople:message:busypeople.example:<workspace>:<message>)`. Textless blocks (`horizontalRule` aside) leave the column NULL when the rendition is empty after a trailing-newline trim. The partial GIN trgm index on `text_content WHERE text_content IS NOT NULL` powers free-text search; trigrams ignore the few Markdown delimiter characters so search remains effective.

The same `BlockMarkdown` derivation feeds the diff's `from` / `to` values, so what a client sees in `text_content` matches what they see when comparing versions.

### File blocks

`image` and `attachment` nodes embed a file from the [`files`](../files/README.md) package, at any depth (in a column, a callout, a table cell...). The client references it by id under `attrs["busypeople.file"]` ([`BlockFileAttr`](file_block.go)):

```json
{ "type": "image", "attrs": { "busypeople.file": "<file UUIDv7>", "alt": "...", "title": "...", "displayWidth": 320 } }
{ "type": "attachment", "attrs": { "busypeople.file": "<file UUIDv7>" } }
```

`CreateVersion` checks each referenced file inside its transaction (once per version, however often it is used), then writes the file's metadata into the node's attrs. These attrs come from the server: anything the client sent under these keys is overwritten.

| Block        | Requirements on the file                                                   | Attrs written                           |
|--------------|----------------------------------------------------------------------------|-----------------------------------------|
| `image`      | Inline-safe raster type (`files.IsInlineSafe`) with known pixel dimensions | `width`, `height` (original, in pixels) |
| `attachment` | None beyond the common ones                                                | `name`, `mimeType`, `size` (bytes)      |

Common requirements are that the file exists, is `ready`, and belongs to the document's workspace. A file from another workspace, a chat file, a call background or a profile picture is reported exactly like a missing one, so file ids cannot be probed across workspaces.

A file that cannot be shown is an `InvalidFileError`, an `ErrInvalidBlock` that names it. An integration needs `files:read` to add a file its document does not have yet (`ErrFilesScope`, checked before the file is looked up); restoring a version or using a template is exempt.

Every file a block references, at any depth, is recorded in `documents_blocks_files` (block, file), whose rows go with the block or the file. A top-level `image` or `attachment` block also stores its file in the `documents_blocks.file` column, exposed as `Block.File`. That column is a foreign key to `files` with `ON DELETE SET NULL`. Every version is kept forever, so `RESTRICT` would make a file undeletable once it had been embedded. A block whose file was deleted keeps its content and points at a file that no longer exists.

An image's `displayWidth` attr is the width, in pixels, the image is displayed at in this document; absent or `null` means its original size. It is owned by the client: `CreateVersion` keeps it as sent and never writes it from the file. It only has to be a positive integer no larger than the file's original `width`, otherwise the block is rejected with `ErrInvalidBlock`. Resizing an image changes the document only: the file, its renditions and the server-stamped `width` / `height` stay as they are.

Image blocks render to Markdown as `![alt](file:<id> "title")` and attachments as `[name](file:<id>)`, the characters that would end or format the label escaped (`\]`); imports read a label back without its backslashes. Client-side attrs the Markdown leaves out (`displayWidth`, alignment, ...) are still part of the block: changing them stores a new row like any other edit (see [Block immutability](#block-immutability)).

## Validation

| Constraint                                                                                   | Error                    | Where                            |
|----------------------------------------------------------------------------------------------|--------------------------|----------------------------------|
| Name 1..256 chars                                                                            | `ErrInvalidDocumentName` | `Create`, `Update`               |
| Block type ∈ enum                                                                            | `ErrInvalidBlock`        | `CreateVersion` (pre-flight)     |
| Block `Content` non-empty                                                                    | `ErrInvalidBlock`        | `CreateVersion` (pre-flight)     |
| ≤ 5000 blocks per version                                                                    | `ErrInvalidBlock`        | `CreateVersion` (pre-flight)     |
| `attrs.busypeople.id` is UUIDv7 (when supplied)                                              | `ErrInvalidContent`      | `ParseProseMirror`               |
| The content follows the document's profile (see [Schema](#schema))                           | `ErrInvalidContent`      | `CreateVersion` (in transaction) |
| File block references a valid, ready file of the workspace (see [File blocks](#file-blocks)) | `ErrInvalidBlock`        | `CreateVersion` (in transaction) |
| Image `attrs.displayWidth`, when set, is an integer in 1..original width                     | `ErrInvalidBlock`        | `CreateVersion` (in transaction) |

## Activities

A page records a `projects_activities` row with `subject = 'document'` on **every project it is linked to**:

| Operation                        | Action   |
|----------------------------------|----------|
| `Create` (in a project's folder) | `create` |
| `Update`, `CreateVersion`        | `update` |
| `LinkProject`                    | `update` |
| `Trash`, `Delete`                | `delete` |

**Descriptions and comments** are *invisible* to the activity feed under their own `document` subject. The exception: when a **task or milestone description** is updated (`CreateVersion` or `Update`), the activity is recorded against the *task* (`subject = 'task'` or `'sub_task'`) or the *milestone* (`subject = 'milestone'`) itself, with `details = "description"`. The reverse lookups use [`projects.GetTaskByDescriptionDocument`](../projects/task.go), then [`projects.GetMilestoneByDescriptionDocument`](../projects/milestone.go); a miss on both is silent.

Activities are skipped wholesale when the caller passes `Actor == nil` (seed / system flow). The cleanup of old activity rows is handled by the [`projects`](../projects/README.md) package's retention sweeper.

## AI apps

Writes made with an AI app through MCP (see [viaapp](../viaapp/README.md)) are marked: a document stores the app it was created with (`Document.CreatedViaApp`) and the app of its latest version (`Document.UpdatedViaApp`), which a version saved without one (in the editor or by co-editing) clears; each version (`Version.ViaApp`) and each block row (`BlockRevision.ViaApp`, in the block history) stores its own.

## Errors

| Error                              | Meaning                                                                                                                                                                                     |
|------------------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `ErrNoSuchDocument`                | The requested document does not exist. Mapped to a 404 by the REST layer.                                                                                                                   |
| `ErrInvalidDocumentName`           | Document name is empty or exceeds `MaxDocumentNameLength` (256). Mapped to a 422.                                                                                                           |
| `ErrNoSuchVersion`                 | The requested version does not exist. Mapped to a 404.                                                                                                                                      |
| `ErrInvalidBlock`                  | A `NewBlock` in `CreateVersionParams.Blocks` violates a structural invariant (invalid type, empty `Content`, too many blocks) or a file block references an unusable file. Mapped to a 422. |
| `ErrFilesScope`                    | An integration without `files:read` adds a file to a document. Mapped to a 403 naming the scope.                                                                                            |
| `ErrInvalidContent`                | `ParseProseMirror` got something else than a doc of known blocks: a `*ContentError` with the problem and the block                                                                          |
| `ErrNoSuchFolder`                  | The folder is not in the workspace                                                                                                                                                          |
| `ErrSystemFolder`                  | Changing `/projects`, `/integrations` or the folder of a project or an integration, or creating something directly in `/projects` or `/integrations`                                        |
| `ErrNoIntegrationFolder`           | The caller is not an integration's bot, or its integration has no folder                                                                                                                    |
| `ErrUsedFolderName`                | A sibling folder has the name, whatever its case                                                                                                                                            |
| `ErrTooDeep`                       | A folder would be deeper than `MaxFolderDepth`                                                                                                                                              |
| `ErrInvalidMove`                   | Moving a folder into itself or one of its subfolders                                                                                                                                        |
| `ErrInvalidPosition`               | The siblings to place an item after or before are not in its folder                                                                                                                         |
| `ErrTrashed`                       | Changing a page or folder in the trash                                                                                                                                                      |
| `ErrHomeFolder`                    | Linking a page into its own home folder                                                                                                                                                     |
| `ErrProjectLink`                   | Unlinking a page from a project's folder it is in through the project link                                                                                                                  |
| `ErrLastOwner` / `ErrInvalidOwner` | Removing a page's last owner; an owner who is not an active member                                                                                                                          |
| `ErrInvalidLink`                   | A project or task of another workspace                                                                                                                                                      |
| `ErrInvalidEntry`                  | An access entry whose principal or level is invalid, or a principal given twice                                                                                                             |
| `ErrInvalidPrincipal`              | An access entry's user, group, project or chat is not in the workspace                                                                                                                      |
| `ErrTooManyEntries`                | More than `MaxAccessEntries` (100) access entries                                                                                                                                           |
| `ErrInvalidLevel`                  | An unknown access level                                                                                                                                                                     |
| `ErrDisabled`                      | The workspace has no documents base                                                                                                                                                         |
| `ErrForbidden`                     | The viewer sees the item, but its level does not allow the action                                                                                                                           |
| `ErrQuota`                         | The plan's documents quota is reached                                                                                                                                                       |
| `ErrInvalidThreadActivity`         | A task thread opened on an activity that is not the actor's own status change of the task, or that has a thread                                                                             |
| `ErrInvalidEmoji`                  | A reaction that is neither one emoji nor `:shortcode:` of a custom emoji of the workspace, not deleted                                                                                      |
| `ErrVersionConflict`               | A page changed since the version a change was made on                                                                                                                                       |
| `ErrLiveEditing`                   | New content for a page whose co-editing steps wait for a snapshot, and are not abandoned; or a live save while another integration writes the page live                                     |
| `ErrInvalidEdit`                   | A page edit that cannot apply: an `*EditError` with its position and why                                                                                                                    |
| `ErrTooManyReactions`              | A new emoji on a comment that has `emoji.MaxReactions` (50) distinct ones                                                                                                                   |

## Broker events

| Event                    | Emitted by                                | Payload                                            |
|--------------------------|-------------------------------------------|----------------------------------------------------|
| `DocumentCreated`        | `Create`, `CreateDescription`             | `{document_id, workspace_id}`                      |
| `DocumentUpdated`        | `Update`, `Move`, `Trash`, `Restore`      | `{document_id, workspace_id}`                      |
| `DocumentDeleted`        | `Delete`                                  | `{document_id, workspace_id}`                      |
| `DocumentVersionCreated` | `CreateVersion`, `EndExpiredLiveWritings` | `{version_id, document_id, workspace_id, version}` |

All events are published with `broker.ChannelNormal` and ride the same transaction as the SQL write — consumers see the event only after the row is committed.

## Linked to-dos

A to-do (`taskItem`) linked to a task (`attrs.task`) follows it: its `checked` state is the task's, completed or not, whatever the client sends.

- **On save** (`CreateVersion`), each linked task must be of the document's workspace (`ErrInvalidBlock` otherwise), and `checked` is overwritten from it. A to-do whose task was deleted is unlinked (`attrs.task` dropped): it stays, as a plain to-do, with the state it had. A page is linked to the tasks of its to-dos (`documents_tasks`, flagged `from_todo`); the links of to-dos it no longer has are dropped. Links made by hand (`LinkTask`) stay, and linking by hand a task a to-do already links makes the link a manual one.
- **On read**, `WithTaskStates` sets `checked` from the tasks' live state; a to-do whose task is gone keeps what it stored.
- **In Markdown**, a linked to-do ends its first line with ` {task=<id>}`, even when it has more lines or nested lists, before a hard break's trailing spaces. A to-do whose text really ends like that is written `\{task=...}`, read back as text. An import reads `{task=<id>}` or `{task=#123}` after a space at the end of a to-do's first line, and links the to-do when the `ImportResolver` accepts the task (`ImportTasks`: a task of the workspace for `Import`); otherwise, or without a resolver, the link is dropped and the to-do stays. goldmark splits text at `=`, so the link is read across the texts ending the line.
- **Where a task's to-dos are:** `List` with `TodoTask` keeps the pages linked to the task (`documents_tasks`, whatever its `from_todo`) whose current version has a to-do linked to it, at any depth (a `jsonb_path_exists` on its blocks). Derived on each read, it is never stale.

## References

Every version records what its document references ([`CollectReferences`](references.go)), at any depth, in `documents_references` (document, kind, target), replaced on each version: members and groups mentioned, pages mentioned or linked as a block (`pageLink`), tasks mentioned, targeted by a `task.*` widget or linked from a to-do, projects mentioned or targeted by a `project.*` widget, quoted messages and event cards. Files are tracked apart (`documents_blocks_files`). Targets are not foreign keys: a reference stays when its target goes.

`ReferencingDocuments` lists the documents, not trashed, whose latest version references a target, by name: the backlinks of a page.

When a referenced item changes, `NotifyReference` publishes a `reference.changed` live event (`{reference: {kind, id, action}}`, `action` being `changed` or `deleted`) in every workspace whose documents reference it, and nowhere else. The package listens to the changes it learns of on the normal channel (handler `documents_references`): projects updated or deleted and their members removed, tasks updated, completed, archived or deleted, users updated (names) or removed from a workspace, pages updated or deleted. Groups, messages and events have no such messages yet: their own live events reach clients.

## Properties

A page has properties (`Properties`, `SetProperties`, in `documents_properties`, `documents_reviewers` and `documents_labels`): a status (`Status`: `draft`, `in_progress`, `in_review`, `published`, `archived`, or none), a review date (the page is verified until then), reviewers (active members, `MaxReviewers`) and labels (value ids of the workspace's page label categories, set through [labels](../labels/README.md) in `labels.PagesScope`). `SetProperties` replaces them all on a page that is not trashed. The package wraps the management of page label categories and values (`LabelCategories`, `CreateLabelCategory`, `UpdateLabelCategory`, `DeleteLabelCategory`, `CreateLabelValue`, `UpdateLabelValue`, `DeleteLabelValue`) so that each change publishes `labels.changed`. `LabelCounts` gives facet counts over the pages a viewer sees (not trashed): per value, and per category without a value. `List` filters pages by status, reviewer and a label filter (`ListParams.Labels`); `Search` takes a label filter too.

Every hour, `NotifyDueReviews` (one instance at a time, lock `documents.reviews`) notifies the pages whose review date has come (UTC dates): their reviewers, or their owners without reviewers, among the active members who see the page, get a `document.review_due` notification (`NotificationReviewDue`, data `{document, review_date}`), once per review date; a new date is notified again. In emails, `DescribeReviewDue` reads it as "Specs is due for review".

## Start here

Workspace admins pin pages for newcomers to read first (`documents_start_here`): `PinStartHere` pins a page last (pages only, `ErrNotPage`; of the workspace and not trashed, `ErrNoSuchDocument`; [`MaxStartHere`](start_here.go) (50) at most, `ErrTooManyStartHere`), `UnpinStartHere` unpins it, `OrderStartHere` orders them (the pages given first, in this order, the others after in their order; a page not pinned or given twice is `ErrInvalidStartHereOrder`). `StartHere` lists those a viewer can open, not trashed, in pin order, with their labels: a trashed page stays pinned, hidden until restored. `StartHereAll` lists every pinned page, trashed or not, for the admins managing the list.

Groups and projects have lists of their own (`documents_start_here_teams`, one of `group` and `project` set; deleting the group or the project drops its list): `PinTeamStartHere`, `UnpinTeamStartHere`, `OrderTeamStartHere`, `TeamStartHere` and `TeamStartHereAll` take a [`StartHereTeam`](start_here_teams.go) (`GroupStartHere(id)` or `ProjectStartHere(id)`) and follow the same rules; the caller checks who may read or change them. `HomeStartHere` merges what a viewer reads first: the workspace's pages, then those of each group they are in (by name), then those of each of their projects not archived (by name), each list in its order, in one query. A page in several lists comes once, at its first place, with every list it comes from (`From`); at most [`MaxHomeStartHere`](start_here_home.go) (100).

## Counts and page filter

`Counts` counts what a viewer has waiting, their access resolved once: the pages they review and see whose review date is on or before their local date, the pages in review they see, and their overdue reminders (as `CountReminders`). `PageFilter` gives which pages a viewer sees as query arguments, for other packages' queries ([pulse](../pulse/README.md)).

## Dates and reminders

A date mention (`dateMention`: `date`, optional `time` and `zone`) can ask for a reminder (`remind: true`). A version records the reminders it adds (`documents_reminders`), for its author: those asking for one, and the first date of each to-do not checked, for its task's assignee when the to-do is linked to an assigned task. A reminder whose mention a later version drops is dropped unless sent (a to-do's even then). Every minute, `SendReminders` (one instance at a time, lock `documents.reminders`) notifies the reminders due (`document.reminder`, `NotificationReminder`, data `{reminder, document, block?, date, time?}`, `block` being the reminder's, left out when it has none) to members who still see the page: at the mention's time in its zone (else the member's, the workspace's, then UTC), or at 9:00 in the member's time zone (else the workspace's, then UTC) without a time. `DescribeReminder` reads it as "Reminder: 2026-12-24 in Specs" (or "in a comment", "in a task description", which have no name).

A reminder records its `source` (`mention` for a date asking for it, `todo` for a to-do's date, `chat` for one set from a chat) and, for a page's, its `block`: the `busypeople.id` of the page's top-level block holding the date. An edited block gets a new id, and each save points the page's reminders to the blocks now holding their dates. A date gets one reminder, for whoever first set it (or the task's assignee), from the save that adds it; a save drops a page's reminders whose dates are gone (a to-do's even sent), so a to-do moved to another page gets a new reminder there.

Every reminder can be `done` (since `done_at`). Its member marks a page's date or a chat's reminder done or not (`SetReminderDone`), sent or not: done, it is not sent; undone, it is sent when due, or, already due, it is overdue and settled as sent rather than sent late. A to-do's reminder is done as its to-do is, the source of truth (`ErrTodoReminder` for `SetReminderDone`): checked in the page, or, for a to-do linked to a task, the task completed (a save takes the to-do's state, which follows its task, and a `TaskCompleted` message sets it as the task is completed or reopened elsewhere). A to-do checked before its reminder is sent keeps it, done, and it is not sent; unchecked once due, it is overdue, not sent late.

`CreateReminder` records a reminder a member sets from a chat with `/remindme` (the client parses the command; the caller checks the member reads the chat): a day, maybe a time and zone, maybe a message of the chat, and a note and a description, refused in a private chat (`ErrPrivateNote`), whose content stays end-to-end encrypted. A member has 100 of them waiting at most (`ErrTooManyReminders`). It is sent as `chat.reminder` (`NotificationChatReminder`, data `{reminder, chat, message?, note?, excerpt?, date, time?}`) while the member still reads the chat, and is dropped with its chat; a deleted message leaves it without one. The job runs every minute, so a reminder for a time is sent within a minute of it.

A reminder can also stand alone (`CreateReminder` without a `Chat`, source `note`, `ReminderNote`): neither of a page nor of a chat, it is its note, then required (`ErrNoteRequired`), with a day, maybe a time and zone. Any active member of the workspace can be reminded so (`ErrNoSuchRecipient` otherwise), within the same limits (100 waiting each, 50 set for others). It is sent as `reminder` (`NotificationNoteReminder`, data `{reminder, note, excerpt?, created_by}`, `created_by` being who set it, the member themselves or another, the actor when another) while the member is still an active member; `DescribeNoteReminder` reads it as "Julien reminds you: blah", or "Reminder: blah". It is listed, turned off, marked done and cancelled like the others, with no page, block, chat nor message.

The note is the reminder's title, on one line (`MaxReminderNote`, 140 characters); the `Description`, its details, is plain text with its line breaks (`MaxReminderDescription`, 4000 characters) and needs a note (`ErrNoteRequired`), so that a client that knows no description still has something to show. A client made before the descriptions gives none (nil) and may send a note of 1000 characters: `SplitReminderNote` ends it after its first line, else its last sentence that fits, the rest being the description, else between two words with an ellipsis, the description being then the whole text. With a description, even empty, a longer note is `ErrNoteTooLong`. The notifications hold the reminder's id and the first 200 characters of the description (`excerpt`), which the emails show too.

`GetReminder` returns one reminder, of the member (while they still see its page or read its chat) or set by them for another. `UpdateReminder` changes the note, description, date, time or zone of one a member set for themselves, from a chat or alone, until it is sent (`ErrReminderSent`); a page's follows its page, and one set by another member is not theirs to change (`ErrReminderNotEditable`).

A member can remind another from a chat (`/remind @paul`, `CreatedBy` another member than `User`): Paul must be an active member of the workspace who reads the chat too (`ErrNoSuchRecipient`), and a member has 50 reminders set for others waiting at most (`ErrTooManyReminders`), besides Paul's own 100. The reminder is Paul's: he lists it and turns it off as his own, and its notification names who set it (`created_by` in its data, and the actor: "Julien reminds you: blah"). Its setter lists the reminders they set for others (`ListRemindersSetForOthers`) and cancels one before it is sent (`CancelReminder`). `created_by` is null for the reminders of pages.

`ListReminders` lists a member's reminders in a workspace, of the pages they see, the descriptions of the projects they see, the comments of either (a comment follows its page or its task's project, as in `DocumentLevels`) and the chats they read, by when they are due (the SQL function `documents_reminder_due`, with the job's time zone rules; an unknown zone name falls to the next), optionally by state: `overdue` (due, neither done nor turned off, sent or not, any source; oldest first), `upcoming` (not due yet, neither done nor turned off; soonest first), `done` (latest done first), and, for older clients, `sent` and `disabled` (turned off before sent). `CountReminders` counts them, for a badge. `SetReminderDisabled` turns a member's reminder off (`disabled_at`; it is then not sent) or back on, until it is sent (`ErrReminderSent`); another member's is `ErrNoSuchReminder`, and so is one whose page or task the member no longer sees, or whose chat they no longer read, for `SetReminderDone`, `UpdateReminder` and `GetReminder` too. The reminders of a trashed page and its comments, and of a deleted comment, are neither listed nor sent. The date stays in the page.

Every change of a member's reminders (set, sent, turned off, done or not, dropped) sends them, and only them, a `reminders.changed` live event (`EventRemindersChanged`, data `{}`).

A to-do linked to a task syncs its first date mention with the task's due date: a save sets the due date from it (`UpdateTask`, except on an archived project's task), and a reader sees the task's due date in it (`WithTaskStates`), as for its checked state. A date without a time is midnight UTC; a to-do without a date leaves the due date as is.

## Mentions

A version notifies, through [notifications](../notifications/README.md) (kind `document.mention`, `NotificationMention`), the members it newly mentions: those its previous version did not mention, at the first top-level block that does (data `{document, version, block}`, the block being its stored row). A member mention notifies the member, if active; a group mention notifies the group's active members, unless the group has more of them than the `documents.group_mention_max` workspace setting (`WorkspaceGroupMentionMax`, 100 by default): then it notifies no one, and the version is still saved. Only members who view the document are notified, never the author, and each at most once per version (dedupe key `document.mention:<document>:<version>`). Mentioning a member again after removing the mention notifies them again.

`documents.group_mention_max` ranges from 1 to the instance setting `documents.group_mention_max_cap` (100 by default, `MaxGroupMention` at most). In the notification emails, `DescribeMention` reads a mention as "Ada mentioned you in Specs" (a description or a comment by what it is).

## Custom emoji

A `customEmoji` inline node (`shortcode`, without colons; every profile) is a [custom emoji](../customemoji/README.md) of the workspace. The schema checks the shortcode's form only: the node of a deleted emoji stays, and shows as its `:shortcode:`. Markdown writes it `:shortcode:`, and so do the blocks' text, search, version diffs and notification emails. A Markdown import reads `:shortcode:` as the node when the `ImportResolver` accepts it as a live emoji of the workspace (`ImportEmoji`, asked once with every candidate), at the start of a text or after a character that is not a letter or digit, so `10:30:00` and links stay text; code stays text too. Exports draw a live emoji's image in HTML and PDF, its `:shortcode:` otherwise ([docexport](../docexport/README.md)).

## Search

`Search` finds the pages of a workspace, not trashed, the viewer sees (the same filter as `List`), whose name or latest version's text (the blocks' Markdown) holds words starting with each word looked for (10 at most), with PostgreSQL full-text search and the `search_unaccent` configuration: language-neutral, and blind to case and accents, so `dejeuner` finds `Déjeuner` and the reverse. No index serves it: it reads the text of every page of the workspace. Results come best first (a name match counts twice), each with an excerpt of its best matching block, matches between U+0002 and U+0003.

## Favorites, recent pages and trash

Members keep favorite pages (`AddFavorite`, `RemoveFavorite`, `Favorites`: 200, newest first) and the pages they opened lately (`Opened` records one, `Recents` lists the 50 latest); callers keep those the member still sees. `Trashed` lists the trashed pages and the folders trashed themselves (not with a parent); `Purge` deletes a trashed page for good (`ErrNotTrashed` otherwise), `PurgeFolder` a trashed folder with its subfolders and the pages in them, and `PurgeItems` a batch of trashed pages and folders, pages first, each on its own: items not trashed or already gone are skipped with why (`SkipNotTrashed`, `SkipGone`). Every hour, `PurgeTrash` (one instance at a time, lock `documents.trash`) deletes for good the pages and folders trashed longer than their workspace's `documents.trash_retention_days` (`WorkspaceTrashRetention`, 30 by default, at most the instance setting `documents.trash_retention_days_cap`, 365 by default, `MaxTrashRetention` at most).

## Imports

`Import` creates a page from Markdown (CommonMark with GitHub's tables, strikethrough and task lists, through goldmark) or HTML (`golang.org/x/net/html`), 1 MiB at most; `ConvertImport` is the conversion alone. What the page schema holds is kept: headings (deeper than 3 become level 3), paragraphs, bold, italic, underline, strikethrough, code, links (with an accepted target), bullet, ordered and to-do lists, quotes, code blocks (with an accepted language), Mermaid diagrams (a ` ```mermaid ` fence, or a `<pre>` with the class `mermaid` or `language-mermaid`; 20,000 characters at most, else they stay code), tables, rules and line breaks. Code takes no other mark: inside bold, italic, strikethrough, underline or a highlight it keeps code alone, and inside a link it stays a plain link. Images become links, since pages only embed files of the workspace; raw HTML in Markdown, scripts and styles are left out, other elements become text. The page is named after the first heading (or the HTML title), else "Imported page", and its content is checked like any save. A Markdown page starting with a first-level heading loses that heading when more follows, since the Markdown export writes the page's name there.

Markdown imports also read what the Markdown export writes, so an export imports back as it was (see `import_busypeople.go`, `import_syntax.go`):

| Markdown                                                                            | Becomes                                                                                        |                                     |
|-------------------------------------------------------------------------------------|------------------------------------------------------------------------------------------------|-------------------------------------|
| A paragraph holding only `[<widget kind>](x-busypeople:project\                     | task:...)`                                                                                     | `widget {kind, target, config: {}}` |
| A paragraph holding only `[#page](x-busypeople:page:...)`                           | `pageLink`                                                                                     |                                     |
| A paragraph holding only `[event](x-busypeople:event:...:<id>[/<occurrence>])`      | `eventCard`                                                                                    |                                     |
| A paragraph holding only `[message](x-busypeople:message:...)`                      | `messageQuote`, for a message of a chat of the workspace that is not private, else text        |                                     |
| A paragraph holding only `[<name>](x-busypeople:file:...)` or `![alt](... "title")` | `attachment` or `image`, for a file of the workspace (checked like a save, never fetched); the short `file:<id>` too |                                     |
| `[@member]`, `[@group]`, `[#page]`, `[%project]`, `[$task]` links inline            | `mention`                                                                                      |                                     |
| `:shortcode:` of a live custom emoji of the workspace                               | `customEmoji` (see [Custom emoji](#custom-emoji))                                              |                                     |
| `- [ ] text {task=<id or #123>}` (end of a to-do's first line)                      | `taskItem` linked to the task (see [Linked to-dos](#linked-to-dos))                            |                                     |
| `[TOC]`, `$$` lines around LaTeX, `$...$`                                           | `tableOfContents`, `mathBlock`, `mathInline` (no space inside the dollars: prices stay text)   |                                     |
| A quote starting `[!VARIANT]`, maybe an emoji                                       | `callout`; GitHub's `NOTE` and `IMPORTANT` are `info`, `CAUTION` `danger`, unknown ones `info` |                                     |
| `==text==`, `<u>text</u>`                                                           | highlight (yellow), underline                                                                  |                                     |
| `<details><summary>...</summary>...</details>`                                      | `details`, the Markdown inside parsed too                                                      |                                     |
| `<br>` in a table cell                                                              | `hardBreak`                                                                                    |                                     |
| A bold paragraph right before a diagram, image, table or widget                     | That block's title                                                                             |                                     |

A link must name this instance's domain and the page's workspace, with UUID ids; otherwise, like the short `<kind>:<id>` links (but a file's `file:<id>`), its label stays text. A file the import may not embed stays its link's text, unless `ImportParams.StrictFiles` asks to refuse it (`ErrInvalidBlock`, naming the file). With `LinkBase.ImageWidths` (the MCP tools set it, and `ImportParams.ImageWidths` for `Import`), an image's display width is written after it, `![alt](...){width=320}`, and read back; otherwise Markdown leaves it out, as in `text_content`, diffs and exports. Ordered lists keep their start. Not read back: date mentions (plain text), titles of code and math blocks, descriptions, columns, cell attributes and highlight colours.

## Guests

`GuestPage`, `GuestPageVersion` and `GuestPageHasFile` read a page for someone from outside the workspace invited to it (see [guests](../guests/README.md#reading-a-page), which checks who they are): its latest saved version, never the co-editing in progress.

`GuestContent` rebuilds the content from a list of what guests may see ([guest_view.go](guest_view.go)), so that a node, a mark or an attribute added to the schema stays hidden until it is added there too:

- nodes keep their type, so that the page keeps its shape, and their block id;
- mentions and widgets keep their kind (and a widget its title and description, which its author wrote), without what they refer to nor their settings; page links, quoted messages and event cards keep nothing;
- to-dos keep whether they were checked when the version was saved, without their task;
- dates lose their reminder, and texts their comment marks.

## Page edits

AI apps change pages in Markdown (MCP `update_document`), and members through the API (the REST rich text routes). `ConvertMarkdown` converts Markdown into blocks like `ConvertImport`, a leading first-level heading kept. `ReplacePage` replaces a version's blocks with Markdown; `EditPage` applies edits in order, all or none, an `*EditError` (an `ErrInvalidEdit`) telling which cannot apply and why:

| Action            | Does                                                                                                                           |
|-------------------|--------------------------------------------------------------------------------------------------------------------------------|
| `replace_section` | Replaces a section with Markdown; none removes it                                                                              |
| `insert_section`  | Inserts Markdown after a section, or at the end of the page without a heading                                                  |
| `remove_section`  | Removes a section                                                                                                              |
| `replace_text`    | Replaces a piece of the page's Markdown (blocks joined by a blank line) that occurs once, converting again the blocks it spans |

A section is a heading and what follows it, up to the next heading of the same or a higher level. Its heading is named by its exact text (`Plans`), with its level (`## Plans`) to tell apart headings of the same text; a missing heading, or several of the text (and level), is refused with a message saying what to give. Nothing outside what an edit replaces changes, and a block an edit writes with the Markdown and type of a block it replaced becomes that block again: blocks keep their JSON and id, so what Markdown does not carry (comment marks, mentions, files, colours, properties) and their history stay.

`UpdatePage` saves on the version the change was made on: `ErrVersionConflict` when the page changed since (`PageVersion` refuses an older version the same way). New content is refused with `ErrLiveEditing` while co-editing steps wait for a snapshot, since the version would drop them, unless they are abandoned: none pushed for `AbandonedStepsAfter` (2 minutes) and no editor left on the page, as when an editor closed their tab before their client saved a snapshot. The save then drops them, with a warning in the logs (document, number of steps, last push); when the editors cannot be read, the steps are kept and the content refused. New content is saved like a plain save (see [Co-editing](#co-editing)), so a step a co-editor pushes during the save is still dropped on reset. Threads whose text or block the new version no longer holds are detached (see [Comments](#comments)).

The REST routes read and write Markdown under `MarkdownLinks` (the workspace's links, with image widths). `MarkdownBlocks` converts the Markdown of a comment, a description or a page (`ConvertMarkdown` with the import's resolver: to-dos linking the workspace's tasks, quotes of its public chats' messages, its live custom emoji; the files are checked when the blocks are saved); it has no block for Markdown that shows nothing and refuses more than `MaxImportSize` (`ErrInvalidImport`). `ContentMarkdown` renders blocks the way they read back. `SaveMarkdown` saves a new version of a page or a description (not a comment's body) from Markdown written on its latest version: `ReplacePage` over that version's blocks, the linked to-dos with their live state, then saved like `UpdatePage` new content (`ErrVersionConflict`, `ErrLiveEditing`, detached threads), so a block written as it was keeps its id and the threads on it.

## Live writing

An integration that updates a page every few seconds, such as a live transcript, saves it with `SaveLive` (pages only, ProseMirror blocks or Markdown), on the version its content was written on:

- **The first save** creates a version, like any save: `version.created`, the followers' notification, the activity.
- **The next ones** replace the content of that version, as long as it is the latest: no version is added, so an hour of updates leaves one version, and the numbers have no gap. Its diff stays the one with the version before it. A block only that version holds changes in place and keeps its id; a block of the version before is replaced, as in any save. Threads, mentions, reminders and references follow as in any save. The decisions on the version are dropped (`approvals.changed`): its content changed. They tell neither the followers, the integrations nor the activity feed. The same content changes nothing.
- **Each save** starts co-editing again (see [Co-editing](#co-editing)), though the version keeps its number: whoever has an older text open gets `ErrCollabReset`. `live.saved` tells clients to read the version again.

`documents_live` marks the page (`LiveWriting`: the version, the writer, since when, until when), for `LiveWritingExpiry` (1 minute) after each save. A writer with nothing new saves the same content again before. The mark goes, with `live.ended`, when any other version is saved (the writer ends with a plain save), or when it expires: a job (`runLiveWritingJob`, every 10 seconds, one server at a time) then announces the version left as if it was saved then.

Refused with `ErrVersionConflict` when someone saved a version since, and with `ErrLiveEditing` while co-editing steps wait for a snapshot or another integration writes the page live. Give people read access while a page is written live: those who edit it make the next saves fail, or lose what they had not pushed.

## Templates and following

A page can be flagged as a template (`SetTemplate`, `documents_templates`, `templates.changed` live event); `Templates` lists them. `CreateFromTemplate` creates a page whose first saved version is a template's content (any page works), its blocks as new ones.

Members follow pages (`Follow`, `Following`, `documents_followers`). A new version (the `DocumentVersionCreated` broker message, which now carries its author) notifies the followers but its author, among the active members who see the page, as `document.updated` (`NotificationUpdated`, data `{document, version}`), once an hour at most per page (the dedupe key holds the hour). The handler (`documents_followers`, normal channel) runs once per cluster. `DescribeUpdated` reads "Ada updated Specs".

## Comments

A page has comment threads (`documents_threads`): a thread is anchored in the text by `comment` marks naming it (`attrs.thread`), which the client sets after opening it, and keeps the block and the text (`quote`, 1000 characters) it was opened on. A member who only comments sets the mark through co-editing steps limited to comment marks (see [Co-editing](#co-editing)). A thread has an anchor, from what it was opened with: `text` (a quote; the client marks the text), `block` (a top-level block and no quote: a widget, a diagram, an image, any block; nothing to mark, so commenters open them even without co-editing) or `page` (neither). A thread's block follows its block: opening one on an id a save replaced takes the block that replaced it (100 edits back), each save moving a block's threads to the block replacing it (`MoveThreadBlocks`, with a `comments.changed` live event), and reading one returns the current id with the ids the block had before (`BlockIDs`), since an editor may still hold one. A block thread on a block the page does not hold is `ErrNoSuchBlock`. A text thread is orphaned when a version saved after it no longer marks it (its text was deleted), a block thread when it no longer holds its block; they stay readable. A thread on the whole page is never orphaned. An `UpdatePage` replacing a thread's text or block detaches it instead (`DetachThreads`, `detached_at`, with a `comments.changed` live event): it becomes a thread on the whole page, its quote kept as context. Each comment (`documents_comments`) has a body: a document of the `comment` profile, versioned like any other (its mentions notify), which takes the access of its page. A deleted comment stays in its thread, without a body to show. A comment removed for good, directly or with its thread, page, task, project or workspace, takes its body with it: the `documents_comments_body_delete` trigger deletes the body document.

`EditComment` replaces a comment's body: it saves the new version and deletes the previous ones, so a comment keeps no history (`edited_at`, and the app it was edited with from its body's `updated_via_app`). `Threads` and `Comment` give each comment the app it was written with (`ViaApp`), the app of its last edit (`EditedViaApp`) and its reactions.

### Reactions

`AddCommentReaction` and `RemoveCommentReaction` add and remove a member's reaction to a comment, of a page or of a task (`documents_comments_reactions`): one Unicode emoji, validated by [`pkg/emoji`](../../../pkg/emoji/README.md) like chat reactions, or `:shortcode:` of a [custom emoji](../customemoji/README.md) of the workspace, not deleted (`ErrInvalidEmoji`), at most `emoji.MaxReactions` (50) distinct emoji per comment (`ErrTooManyReactions`). Reacting twice, or removing a reaction that is not there, does nothing and tells nothing. A comment's reactions list each emoji with who reacted, earliest first, emoji in the order they were first used; a deleted comment has none. A page comment's reaction sends `comments.changed`, a task comment's `task.comment.reaction.added` or `task.comment.reaction.removed`.

A reaction with a custom emoji, added or removed, takes the emoji row with `FOR SHARE` first, so its deletion waits for it. The deletion removes every reaction with it from the workspace's comments in its transaction (`RemoveEmojiReactions`): `comments.changed` once for each page, `task.comment.reaction.removed` for each reaction to a task comment.

## Task comments

A task has comment threads too: a thread is on a page (`document`) or on a task (`task`), never both (`documents_threads_target_check`), and a task's go with it. A sub-task's threads are its own. The comments, bodies (the `comment` profile, out of the documents quota), edits and deletions are the page comments', without anchors, resolution or the `documents.comments` setting. The REST routes are under the task (see [resources/projects](../rest/resources/projects/route_task_comments.go)); the comments are read by who sees the project, written by its members and the workspace admins, in a project not archived (an archived task can be commented on).

- `TaskThreads` lists a task's threads, oldest first. Deleted replies are left out; a deleted first comment stays, without its body, while replies to it remain; a thread left with no comment is not listed.
- `CreateTaskThread` opens a thread with its first comment, in the caller's transaction when given one (MCP saves a change and its comment together). With `Activity`, the thread is on a status change: the actor's own `update` (`status`), `complete` (completion or `reopened`), `close` (closing or `reopened`) or `archive` (archiving or `unarchived`) activity on this task, without a thread yet, else `ErrInvalidThreadActivity`. The thread keeps a snapshot of it (`StatusChange`: kind `status`, `complete`, `close`, `reopen`, `archive` or `unarchive`, and the task's status right after, its name kept when the status is renamed or deleted; no status is the implicit todo, without a name), and the activity names the thread (`projects_activities.thread`). `StatusChange.Activity` is zero once the activity retention swept it. It records a `comment` activity on the task (subject `task` or `sub_task`) naming the thread.
- `ReplyTask` adds a comment to a task's thread (one level: replies are not threaded); `TaskComment` reads a comment of a task, not deleted.
- `EditComment` and `DeleteComment` work on both. Deleting the last comment left of a task thread deletes the thread, its comments and their bodies; a page thread stays.

A new thread or reply notifies, but its author, the members it mentions, the task's assignee and creator, and those who opened the thread or wrote in it, each once, among the project's members and the workspace admins: a `task.comment` notification (`NotificationTaskComment`, data `{project, task, parent_task, thread, comment, reason}`), `reason` being `mention`, `assignee`, `creator` or `participant`, a mention winning, then in that order. Its body's mentions send no `document.mention`. `DescribeTaskComment` reads it as "Ada mentioned you in a comment on #42 Ship it", "Ada commented on #42 Ship it".

The changes are published to the project's audience ([`projects.PublishLive`](../projects/README.md#live-events)), in their transaction:

| Event                                                          | Emitted by                                                                          | Data                                                                    |
|----------------------------------------------------------------|-------------------------------------------------------------------------------------|-------------------------------------------------------------------------|
| `task.comment.created`                                         | `CreateTaskThread`, `ReplyTask`                                                     | `project`, `task`, `parent_task`, `thread`, `comment`, `comments_count` |
| `task.comment.updated`, `task.comment.deleted`                 | `EditComment`, `DeleteComment`                                                      | `project`, `task`, `parent_task`, `thread`, `comment`, `comments_count` |
| `task.comment.reaction.added`, `task.comment.reaction.removed` | `AddCommentReaction`, `RemoveCommentReaction` (and `RemoveEmojiReactions`, removed) | `project`, `task`, `parent_task`, `thread`, `comment`, `user`, `emoji`  |

`comments_count` is the task's comments not deleted, as `projects.Task.CommentsCount` gives it; `parent_task` is a sub-task's parent.

`CommentTargets` gives where comments are, by the document of their body: the thread, and the page or the task it is on. It checks no access.

`CreateThread` opens a thread with its first comment and notifies the page's owners; `Reply` notifies the thread's participants (who opened it or commented); both as `document.comment` (`NotificationComment`, data `{document, thread, comment}`), to members who see the page, never the author. `ResolveThread` resolves or reopens a thread. Every change emits a `comments.changed` live event. `DescribeComment` reads a notification as "Ada commented in Specs".

## History, restore and approvals

A changed block is stored as a new row (see [Block identity](#block-identity-busypeopleid)); each version records which row replaced which (`documents_blocks_lineage`). `BlockHistory` walks a block back: the block and the states it replaced, newest first (100 at most), with who wrote each and when. Versions keep their diff (see [Diff column](#diff-column)).

`RestoreVersion` saves an earlier version's content as a new version: the blocks still in the latest version keep their identity, the others come back as new blocks.

Members decide on the latest version of a page (`Approve`, `documents_approvals`): `approved` or `changes_requested`, with a note (1000 characters), one decision per member and version (deciding again replaces it). It notifies the page's owners (`document.approval`, `NotificationApproval`, data `{document, version, decision}`), one notification per member and version: a changed decision refreshes it, unread, at the top and emits `approvals.changed`. The status is not changed automatically. `Approvals` lists the decisions on a version; `DescribeApproval` reads "Ada approved Specs" or "Ada asked for changes to Specs".

People from outside the workspace, invited by email ([`guests`](../guests/README.md)), decide the same way (`ApproveAsGuest`, `documents_guests_approvals`), even on a page with named reviewers. The decision keeps their name and email as long as the version exists, when their invitation is long gone. `Approvals` lists it with the members', with `Guest` instead of `User`. The owners' notification then has no actor and `guest: {id, name}` in its data. [Pulse](../pulse/README.md) and the integrations (`page.approved`) tell their approvals, as members', and name them, without their address; asking for changes is told to neither.

## Co-editing

Co-editing follows the ProseMirror collab "central authority" model: the server orders the steps clients send, without applying them (`documents_steps`, numbered from 1 per document), and clients rebase on the steps they missed. `documents_collab` holds the step version reached, the oldest step kept (`base_version`) and the latest snapshot: the document version holding the content at `snapshot_steps`.

- `Collab` returns where to start: load `DocumentVersion` (the snapshot, or the latest version before any steps), then read the steps after `SnapshotSteps`.
- `PushSteps` appends steps (200 at most, 32 KiB each, valid JSON) on the document version co-editing started from, after the latest step version (`ErrStaleSteps` otherwise: read the missing steps, rebase, send again). It tells the document's editors with a `document.steps` frame (`{document, version, client_id}`); they read the steps through REST.
- A member who comments but does not edit pushes only comment marks (`CommentOnly`), to anchor threads: `addMark` of a `comment` mark naming a thread of the document, or `removeMark` of one naming a thread they opened; anything else is `ErrCommentSteps`. The server reads only each step's type and mark, never its positions.
- `Steps` returns the steps after a step version, 1000 at most; `ErrCollabReset` when some are gone.
- A version saved with `StepsVersion` is a snapshot: it must hold steps from the previous snapshot up to the latest. Steps more than 200 before it are dropped.
- A plain save (no `StepsVersion`: `UpdatePage`, a restore, a description set through REST or MCP, ...) is not blocked: in its transaction, it starts co-editing again from the new version (`ResetCollab`), dropping the steps before it, at a step version past every client's. Whoever opens the document loads the new version; those who have it open reload it on `version.created`, or on their next push or read of `Steps` (`ErrCollabReset`). Without realtime, clients poll `Steps`.

Editors are a realtime [room](../realtime/README.md#rooms) per document (`document:<id>`). Client frames, from members who view the document (checked, then trusted for 30 s): `document.join` and `document.awareness` (`{document, client_id, state}`, the cursor and selection; it also keeps the member in the room, which they leave after 45 s of silence), and `document.leave`. Editors get `document.editors` (`{document, editors}`) when someone joins or leaves, and `document.awareness` (`{document, user, client_id, state}`). `Editors` lists them.

## Live events

Every change of the tree, of an access, or of a page's content writes a [`DocumentEvent`](../broker/messages/document_event.go) to the outbox on `ChannelDocuments`, routed by workspace, in the transaction of the change; [realtime](../realtime/README.md#document-events) delivers it to every socket of the workspace as a `document.event` frame. It carries identifiers only (`LiveEvent`): the folder or page that changed, and the tree levels whose content changed (`folders`, and `root` for the root), so clients reload those levels and what they show of it through REST, which applies each reader's access.

| Type                                                       | Emitted by                                                                                                                                   | Data                                       |
|------------------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------------|--------------------------------------------|
| `folder.created`                                           | `CreateFolder`, `SyncProjectFolder` (a project's folder, `/projects`), `SyncIntegrationFolder`                                               | `folder`, its parent's level               |
| `folder.renamed`                                           | `RenameFolder`, `SyncProjectFolder` (a renamed project), `SyncIntegrationFolder`                                                             | `folder`, its parent's level               |
| `folder.moved`                                             | `MoveFolder`                                                                                                                                 | `folder`, its old and new parents' levels  |
| `folder.trashed`, `folder.restored`                        | `TrashFolder`, `RestoreFolder` (with what is under it)                                                                                       | `folder`, its parent's level               |
| `folder.deleted`                                           | `DropProjectFolder` (a deleted project)                                                                                                      | `folder`, its parent's level               |
| `document.created`, `document.renamed`, `document.deleted` | `Create`, `Update`, `Delete` (pages only)                                                                                                    | `document`, its home's level               |
| `document.moved`                                           | `Move`                                                                                                                                       | `document`, its old and new homes' levels  |
| `document.trashed`, `document.restored`                    | `Trash`, `Restore`                                                                                                                           | `document`, its home's level               |
| `link.added`, `link.removed`, `link.moved`                 | `LinkFolder`, `UnlinkFolder`, `MoveLink`                                                                                                     | `document`, the folder's level             |
| `links.changed`                                            | `LinkProject`, `UnlinkProject` (with the project's folder's level), `LinkTask`, `UnlinkTask`                                                 | `document`                                 |
| `owners.changed`                                           | `AddOwner`, `RemoveOwner`                                                                                                                    | `document`                                 |
| `access.changed`                                           | `SetDocumentAccess`, `SetFolderAccess`                                                                                                       | `document` or `folder`, its parent's level |
| `reference.changed`                                        | `NotifyReference`, on a referenced item's change (see [References](#references))                                                             | `reference`: `{kind, id, action}`          |
| `properties.changed`                                       | `SetProperties`                                                                                                                              | `document`                                 |
| `labels.changed`                                           | a page label category or value created, updated, moved or deleted                                                                            | nothing: reload the label categories       |
| `comments.changed`                                         | `CreateThread`, `Reply`, `EditComment`, `DeleteComment`, `ResolveThread`, a page comment's reactions                                         | `document`                                 |
| `approvals.changed`                                        | `Approve`, `ApproveAsGuest`, `SaveLive` (decisions dropped)                                                                                  | `document`                                 |
| `templates.changed`                                        | `SetTemplate`                                                                                                                                | `document`                                 |
| `version.created`                                          | `CreateVersion` (descriptions too), `EndExpiredLiveWritings`                                                                                 | `document`                                 |
| `live.saved`                                               | `SaveLive`, when it changes the page                                                                                                         | `document`                                 |
| `live.ended`                                               | `CreateVersion` on a page written live, `EndExpiredLiveWritings`                                                                             | `document`                                 |
| `reminders.changed` (only to the members concerned)        | `CreateVersion`, `SendReminders`, `SetReminderDisabled`, `SetReminderDone`, `CreateReminder`, `UpdateReminder`, `CancelReminder`, a task completed or reopened | `{}`                                       |

## Metrics

Declared in [metrics.go](metrics.go) (`bp_documents_<category>_...`), each counted once committed.

| Metric                    | Type    | Labels | Description                             |
|---------------------------|---------|--------|-----------------------------------------|
| `versions_created_total`  | counter |        | Document versions created, one per save |
| `documents_created_total` | counter |        | Pages created                           |
| `documents_deleted_total` | counter |        | Documents deleted for good              |
| `folders_created_total`   | counter |        | Folders created                         |

## Dependencies

- [`broker.Handler`](../broker/README.md) — publishes lifecycle events, and handles the project events
- [`db.Handler`](../db/README.md) — read/write split, transaction helpers
- `IntegrationEvents` → [`integrationevents`](../integrationevents/README.md) — pages created, renamed, moved, trashed, restored, saved (a version) and commented, told to the workspace's integrations (`page.*`); and the members a comment of a page or a task newly mentions (`bot.mentioned`: on a new comment, or those an edit adds; groups and the author left out), its text in Markdown with member mentions written `<@user id>`
- `Files` → [`files`](../files/README.md) — `Get` to resolve the file behind `image` / `attachment` blocks
- `Notifications` → [`notifications`](../notifications/README.md) — `Notify` the members mentioned, `RegisterDescriber` for their emails
- [`projects.Handler`](../projects/README.md) — projects and tasks to link, `RecordActivity` for the shared activity feed, `GetTaskStatus` for a thread's status change, `PublishLive` for the task comment events
- `Workspaces` → [`workspaces`](../workspaces/README.md) — the plan of the quota, owners who are members
- `WorkspaceSettings` → [`workspacesettings`](../workspacesettings/README.md) — `Bool` to read `documents.enabled`, `Int` to read `documents.group_mention_max`
- `log` — component logger
