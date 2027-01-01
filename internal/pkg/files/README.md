# files

Domain package for user-uploaded files: the `files` rows, the bytes behind them, and the renditions derived from images.

## Overview

An upload is a two-step exchange.

1. `Create` registers the metadata — name, declared media type, announced size — picks the storage the bytes will land in, reserves the announced size against the workspace quota and leaves a `pending` row.
2. `Upload` streams the body into that storage, measuring and hashing it on the way past, then flips the row to `ready` in the same transaction that credits `storages.used_bytes`.

Splitting the two means a quota or media-type refusal costs the client nothing but a small JSON round-trip, and it keeps the body-reading path clear of the JSON decoding the generated input parsers would otherwise apply.

Nothing is credited to the storage counter until the row actually flips, and `MarkFileReady` is a compare-and-set on `status = 'pending'`, so a replayed or concurrent upload cannot double-count the same object. Rows that never reach `ready` are swept by the abandoned-upload cleaner, which first removes whatever partial object the failed attempt left behind.

## Handler Interface

| Method                  | Description                                                                                                                                                                                                  |
|-------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Create`                | Registers a file and reserves its announced size; returns a `pending` row                                                                                                                                    |
| `CreateProfilePicture`  | Checks an image is a valid profile picture and stores it, ready, re-encoded with its `avatar` renditions and dominant color (see [Profile pictures](#profile-pictures))                                      |
| `CreateEmoji`           | Checks an image is a valid custom emoji and stores it, ready, re-encoded, without renditions (see [Custom emoji](#custom-emoji))                                                                             |
| `DeleteFiles`           | Deletes files, logging the failures (the pictures a member no longer uses)                                                                                                                                   |
| `DeleteWorkspaceFiles`  | Deletes every file of a workspace with `Delete`, 500 at a time, for the purge of a deleted workspace ([workspacepurge](../workspacepurge/README.md)); stops at the first failure, a later run takes the rest |
| `Delete`                | Removes a file, its renditions and their bytes, refunding the storage counter                                                                                                                                |
| `Get`                   | Retrieves a file by ID                                                                                                                                                                                       |
| `GetContent`            | Opens the stored bytes of a `ready` file (caller closes the reader)                                                                                                                                          |
| `GetVariant`            | Retrieves one rendition by kind and width                                                                                                                                                                    |
| `GetVariantContent`     | Opens the stored bytes of a rendition (caller closes the reader)                                                                                                                                             |
| `GetVariants`           | Lists every rendition of a file                                                                                                                                                                              |
| `List`                  | Paginated list of a workspace's files, with name, media-type and status filters; chat files, call backgrounds, profile pictures and custom emoji left out                                                    |
| `Upload`                | Streams a `pending` file's bytes into storage and marks the row `ready`                                                                                                                                      |
| `UploadToken`           | Signs an upload link token for a `pending` file (see [Upload links](#upload-links))                                                                                                                          |
| `UploadWithToken`       | Streams the bytes of the file a token names, as `Upload`, at most its declared size                                                                                                                          |
| `CleanupPendingOnce`    | Runs one abandoned-upload sweep; exported so tests can drive it without the ticker                                                                                                                           |
| `CleanupUnattachedOnce` | Deletes once the chat files of bots that are in no message after 24 hours (see [Abandoned-upload cleaner](#abandoned-upload-cleaner))                                                                        |
| `StorageUsed`           | Bytes a workspace stores (pending files at their declared size), as the storage quota of its plan counts them                                                                                                |

`DominantColor` gives the color most of an image is (see [Profile pictures](#profile-pictures)). Two helpers are exported for the REST layer: `NormalizeMIME` strips parameters and casing from a media type, and `IsInlineSafe` reports whether one may be served to a browser inline.

## File entity

`File` is a read-only view of a row in the `files` table:

| Method           | Returns                                                                        |
|------------------|--------------------------------------------------------------------------------|
| `ContentHash`    | `[]byte` (SHA-256, nil while pending)                                          |
| `Background`     | `bool` (a call background image)                                               |
| `Chat`           | `types.NullIDV7` (the chat of a chat file)                                     |
| `ChatMessage`    | `types.NullIDV7` (the message a chat file is attached to)                      |
| `CreatedAt`      | `time.Time`                                                                    |
| `DeclaredBytes`  | `int64`                                                                        |
| `Dimensions`     | `(int32, int32, bool)` (original image width and height; false for non-images) |
| `ID`             | `types.IDV7`                                                                   |
| `IsReady`        | `bool`                                                                         |
| `MimeType`       | `string`                                                                       |
| `Name`           | `string`                                                                       |
| `Path`           | `string`                                                                       |
| `ProfilePicture` | `bool` (a member's profile picture)                                            |
| `Emoji`          | `bool` (a custom emoji's image)                                                |
| `SizeBytes`      | `int64`                                                                        |
| `Status`         | `repository.FileStatus`                                                        |
| `Storage`        | `types.IDV7`                                                                   |
| `UploadedAt`     | `*time.Time`                                                                   |
| `Uploader`       | `types.NullIDV7`                                                               |
| `Workspace`      | `types.IDV7`                                                                   |

`Variant` is the equivalent view of a `files_variants` row, exposing `CreatedAt`, `Height`, `ID`, `Kind`, `MimeType`, `Path`, `SizeBytes` and `Width`.

## Errors

| Error                   | Condition                                                                                                      |
|-------------------------|----------------------------------------------------------------------------------------------------------------|
| `ErrAttached`           | Changing a chat file attached to a message (it goes with it)                                                   |
| `ErrContentMismatch`    | Uploaded bytes sniff as a type the instance refuses                                                            |
| `ErrInvalidPicture`     | A profile picture is refused (a `*PictureError` naming its `Problem`)                                          |
| `ErrNameInvalid`        | File name is empty or longer than 255 characters                                                               |
| `ErrNoStorage`          | The workspace has no storage, or an unavailable one                                                            |
| `ErrNoSuchFile`         | File not found by ID                                                                                           |
| `ErrNoSuchVariant`      | File has no rendition of the requested kind and width                                                          |
| `ErrNotPending`         | Content was already uploaded, or the row was never awaiting it                                                 |
| `ErrNotReady`           | Content requested before the bytes landed                                                                      |
| `ErrQuota`              | Storing the file would exceed the workspace's storage quota                                                    |
| `ErrTooLarge`           | File exceeds the instance's maximum upload size                                                                |
| `ErrUnsupportedMIME`    | Media type is refused by the allowlist or the built-in deny list                                               |
| `ErrInvalidUploadToken` | Upload token malformed, forged, expired, or for a file whose declared size changed                             |
| `ErrWorkspaceFilesLeft` | `DeleteWorkspaceFiles` listed files it could not read (a replica behind the primary): a later run deletes them |

## Upload links

An upload link lets an app send a file's content without other credentials: the MCP tool `create_upload` gives one out, and the [files resource](../rest/resources/files/README.md) takes the content at `PUT /files/uploads/{token}`. `UploadToken` signs, with HMAC-SHA256 and the `files.upload_url_secret` setting, the file's id, the size it declared and an expiry (`files.upload_url_duration`, one hour by default, a minute to a day). `UploadWithToken` checks the signature and the expiry, then that the file still declares that size, and uploads the body as `Upload` does, its ceiling lowered to the declared size: a heavier body is `ErrTooLarge`. Nothing is stored for a token: a file takes its content once (`ErrNotPending`), so a token works once.

The secret is generated at the first start, when the setting is empty (`OnStart` hook). Changing it voids every link given out.

## Access rules

`RequireInWorkspace(file, workspace)` reports a file of another workspace as missing (`ErrNoSuchFile`): ids are shared between workspaces, so answering "not yours" would let members probe them. `RequireWriter(file, user)` checks a user may upload a file's content or delete it: a chat file or a call background is its uploader's (`ErrNoSuchFile` to anyone else), and a chat file only while no message shows it (`ErrAttached`): before it is sent, or once an edit removed it (`File.Removed`), to delete it. Reading a chat file or a background follows the rules of [chats](../chats/README.md) (`CheckFileAccess`, `CheckBackgroundFileAccess`), which imports this package.

## Chat files

A file registered with `CreateParams.Chat` belongs to that chat (`files.chat`); [chats](../chats/README.md) attaches it to one message (`files.chat_message`). `List` leaves chat files out, and [documents](../documents/README.md) refuses them in file blocks: only the chat's members may read them, a rule the [files resource](../rest/resources/files/README.md) enforces through `chats`, and only their uploader changes them while no message shows them (`RequireWriter`). This package only stores the scope; the caller checks the uploader may post in the chat.

## Call backgrounds

A file registered with `CreateParams.Background` (`files.background`) is a call background image of [chats](../chats/README.md#call-backgrounds): `List` leaves it out, documents refuse it, and the [files resource](../rest/resources/files/README.md#call-backgrounds) lets its uploader read it, and the workspace once it is a shared background. A file is a chat file, a background or a profile picture, only one of them. This package only stores the flag; chats checks what a background may be.

## Profile pictures

`CreateProfilePicture` stores a member's profile picture for [memberpictures](../memberpictures/README.md), which makes it the member's. The image is read whole, up to `ProfilePictureMaxBytes` (5 MiB), and checked from its header before any pixel is decoded; a refusal is a `*PictureError` (matching `ErrInvalidPicture`) naming its `Problem`:

| Problem      | When                                                                                         |
|--------------|----------------------------------------------------------------------------------------------|
| `too_heavy`  | Over 5 MiB                                                                                   |
| `format`     | Not a JPEG, PNG, WebP or GIF, detected from the content (the declared type is ignored)       |
| `too_large`  | A side over `ProfilePictureMaxSize` (2048 px)                                                |
| `too_small`  | A side under `ProfilePictureMinSize` (128 px)                                                |
| `not_square` | Sides differing by more than `ProfilePictureSquareTolerance` (1 px, for croppers that round) |
| `animated`   | A GIF of more than one frame                                                                 |

The image is cropped to its centred square (dropping the tolerated pixel), scaled to 512 px at most, and re-encoded, which drops its metadata (EXIF included): JPEG, or PNG when it has transparency. Its `avatar` renditions are always made at each of `AvatarWidths` (64, 128 and 256 px), upscaling a smaller picture. Its dominant color (`DominantColor`, on the 64 px rendition) puts the opaque pixels in 4096 buckets (4 bits a channel), averages the fullest bucket's pixels and keeps the lightness between 25 % and 75 %, so initials stay readable on it; it is `#rrggbb`, mid grey without an opaque pixel.

The file is `files.profile_picture`: `List` leaves it out, and the [files resource](../rest/resources/files/README.md) lets the workspace's members read it but nobody change or delete it. The quota is checked against the picture and its renditions together; they are written, then recorded ready with their renditions and credited in one transaction, and whatever was written is removed on failure. A file is a profile picture, a custom emoji, a chat file or a call background, never two of them.

## Custom emoji

`CreateEmoji` stores the image of a [custom emoji](../customemoji/README.md), which records it under its shortcode. The rules and problems are those of profile pictures, with smaller sizes: up to `EmojiMaxBytes` (256 KiB), sides from `EmojiMinSize` (32 px) to `EmojiMaxSize` (512 px), square within 1 px, not animated. The image is cropped to its centred square, scaled to `EmojiStoredSize` (128 px) at most and re-encoded, which drops its metadata: JPEG, or PNG when it has transparency. It has no renditions and no color.

The file is `files.emoji`: `List` leaves it out, documents refuse it as an image block, integrations hear nothing of it, and the [files resource](../rest/resources/files/README.md) lets the workspace's members (and any integration token) read it but nobody change or delete it: only the emoji routes do. It counts against the storage quota like any file.

## Storage layout

Every path component is server-generated — no part of a client-supplied name reaches the backend:

```
workspaces/<ws-shard>/<workspace-id>/<file-shard>/<file-id>
workspaces/<ws-shard>/<workspace-id>/<file-shard>/<file-id>.variants/<kind>-<width>
```

Each `<...-shard>` is three directory levels built from the last six hex characters of the following id, last pair first. For example, workspace `019e06b5-c039-7d20-b172-7efe683205ba` gives `ba/05/32`:

```
workspaces/ba/05/32/019e06b5-c039-7d20-b172-7efe683205ba/<file-shard>/<file-id>
```

Sharding keeps every directory of a disk-backed storage at most 256 entries wide per level. The trailing characters are used because they are random in a UUIDv7; the leading ones encode the creation time and would pile entries into the same few directories.

Grouping by workspace keeps a local-filesystem backend browsable and makes a per-workspace purge a single prefix delete. Each row stores its own `path`, so changing this layout never moves existing objects: they stay where they were written.

## Quota accounting

`checkStorageQuota` mirrors `documents.checkDocumentsQuota`:

| Situation                            | Outcome    |
|--------------------------------------|------------|
| Workspace has no plan                | No limit   |
| Assigned plan was deleted            | No limit   |
| Assigned plan has no `Storage` limit | No limit   |
| Accounted bytes + incoming > limit   | `ErrQuota` |

The accounted total counts `ready` rows at their measured size **and** `pending` rows at their declared one. Counting the reservation is what stops a burst of concurrent registrations from collectively overshooting the limit while every individual check still sees headroom; the cleaner gives those bytes back when an upload never lands.

`Upload` re-checks the quota when a body arrives heavier than announced, since the declared size is a claim rather than a guarantee.

## Media-type handling

Two independent guards, because one is operator-editable and the other is not:

- **Deny list** (`deniedMIMEs`, in code): HTML, XHTML, SVG and script types are refused whatever the allowlist says. Each is something a browser will execute in the origin of whoever opens it.
- **Allowlist** (`files.allowed_mime_types` setting): empty allows everything the deny list permits; a populated value is exhaustive, with a trailing `/*` entry allowing a whole tree.

On upload, the leading 512 bytes are sniffed with `http.DetectContentType` *before* anything is written. The sniff deliberately does not re-run the allowlist — `DetectContentType` is coarse, returning `application/octet-stream` for most document formats and `text/plain` for every text one, so matching it against an operator's allowlist would reject a pile of legitimate uploads. What it reliably catches is the two cases that matter: content that is executable in a browser, and content claiming to be an image while being something else.

## Image dimensions

When the declared media type is `image/*`, `Upload` reads the original's pixel width and height while the body streams to storage. The bytes are teed through a pipe into `image.DecodeConfig`, so only the header is parsed: nothing is buffered and the stored object is not read a second time, whatever the size of the file. The dimensions are stored in `files.width` / `files.height` by the same `MarkFileReady` statement that flips the row to `ready`. Formats this build cannot decode, and every non-image, leave both columns NULL. A failed probe never fails the upload.

Image blocks in [`documents`](../documents/README.md) rely on these dimensions.

## Thumbnails

Generated synchronously at the end of a successful upload, for `image/*` sources only, at each width in `files.thumbnail_widths`. A width at or above the source is skipped rather than upscaled.

Failure is never fatal: the original bytes are already safe, so an undecodable source, an oversized image or a backend hiccup leaves the file without renditions rather than failing the request.

Two guards bound the work: `image.DecodeConfig` is read before any pixel is decoded and the image is skipped past ~50 MP, and sources over 32 MiB are not buffered at all. Decoding allocates roughly four bytes per pixel whatever the compressed size, so a few-kilobyte file declaring 40000×40000 would otherwise ask for gigabytes.

Renditions are encoded as PNG when the source carries alpha and JPEG otherwise, and their bytes are folded into the same `storages.used_bytes` accounting as the original.

## Abandoned-upload cleaner

An hourly ticker sweeps `pending` rows older than 24 hours — comfortably longer than any plausible upload, so a client still pushing bytes never has its row deleted mid-transfer. Each sweep claims at most 500 rows, so a backlog drains over several passes instead of holding one long transaction.

The object is removed before the row: a row deleted while its bytes survive is unreclaimable, whereas an object deleted while the row survives is simply retried on the next sweep. A pending row never credited `used_bytes`, so nothing is debited.

The same ticker deletes the chat files a bot uploaded, or whose uploader is gone, that are in no message 24 hours later (`CleanupUnattachedOnce`, 500 at most), bytes and accounting included. A file attached meanwhile stays: each is checked again under a lock. People's stay, since an app may keep a draft with them.

## Metrics

Declared in [metrics.go](metrics.go) (`bp_files_<category>_...`).

| Metric                        | Type      | Labels   | Description                                                                                                       |
|-------------------------------|-----------|----------|-------------------------------------------------------------------------------------------------------------------|
| `uploads_total`               | counter   | `result` | Uploads: `ok`, `too_large`, `refused` (content not accepted, quota reached, file not awaiting content) or `error` |
| `uploads_size_bytes`          | histogram |          | Size of the files uploaded                                                                                        |
| `downloads_total`             | counter   | `kind`   | File contents opened for reading: `content` (the file) or `variant` (a rendition)                                 |
| `downloads_bytes_total`       | counter   | `kind`   | Bytes read from file contents: `content` or `variant` (what a download sent, up to where it stopped)              |
| `renditions_total`            | counter   | `result` | Renditions (thumbnails): `ok`, `skipped` (the image cannot be decoded, is too large or has no source) or `error`  |
| `renditions_duration_seconds` | histogram |          | Time to render and store a rendition                                                                              |

## Dependencies

| Dependency                                            | Description                                                                     |
|-------------------------------------------------------|---------------------------------------------------------------------------------|
| [`IntegrationEvents`](../integrationevents/README.md) | Library files ready or deleted, told to the workspace's integrations (`file.*`) |
| [`Plans`](../plans/README.md)                         | Per-workspace storage limits                                                    |
| [`Settings`](../settings/README.md)                   | Upload ceiling, media-type allowlist, thumbnail config, upload link secret     |
| [`Storage`](../storage/README.md)                     | Storage rows and their live drivers                                             |
| [`Workspaces`](../workspaces/README.md)               | Workspace storage and plan assignment                                           |
| [`db.Handler`](../db/README.md)                       | Database access                                                                 |
| `*zap.Logger`                                         | Structured logging                                                              |

## fx integration

```go
fx.New(
    files.Module,
    // ...
)
```

The module registers `OnStart` / `OnStop` hooks driving the abandoned-upload cleaner, which also deletes the unattached files of bots.
