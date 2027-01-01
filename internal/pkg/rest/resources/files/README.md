# resources/files

REST endpoints for user-uploaded files.

## Overview

The `files` resource exposes a two-step upload, streamed downloads, listing and deletion for a workspace's files. Every endpoint requires an authenticated workspace member, and every file is scoped to the workspace named by the `x-busypeople-workspace` header.

A file identified in another workspace is reported as `404 Not Found` rather than `403 Forbidden`: identifiers share one table across workspaces, and answering "that exists but is not yours" would let any member of any workspace probe for identifiers belonging to others.

## Chat files

A file registered with `chat` belongs to that chat ([chats](../../../chats/README.md#attachments)); every route applies its rules and answers `404` to anyone else:

| Route                                           | Allowed                                                                                                                                                                                                                                                                                                              |
|-------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `POST /files` with `chat`                       | members of a writable chat (`422` on `chat` otherwise, `409` for a read-only chat); a private chat only takes `application/octet-stream` files, encrypted by the client (`422` on `mime_type` otherwise)                                                                                                             |
| `GET /files/{id}`, `/content`, `/variants/...`  | its uploader before it is sent; the chat's readers after (its members; anyone in the workspace for a public channel, but those banned from it); workspace admins once its message is deleted (admin log). Once an edit removed it from its message: its uploader, the chat's admins and workspace admins (admin log) |
| `PUT /files/{id}/content`, `DELETE /files/{id}` | its uploader, before it is sent, or once an edit removed it from its message; `409` while the message shows it                                                                                                                                                                                                       |

Chat files never appear in `GET /files`.

## Call backgrounds

A file registered with `background: true` is a call background image ([chats](../../../chats/README.md#call-backgrounds)), made a background with `POST /chats/backgrounds` once uploaded:

| Route                                           | Allowed                                                                                                                     |
|-------------------------------------------------|-----------------------------------------------------------------------------------------------------------------------------|
| `POST /files` with `background`                 | a JPEG, PNG or WebP image of up to 10 MB, when the workspace allows custom backgrounds (`403` otherwise); never with `chat` |
| `GET /files/{id}`, `/content`, `/variants/...`  | its uploader; anyone in the workspace once it is a shared background                                                        |
| `PUT /files/{id}/content`, `DELETE /files/{id}` | its uploader (deleting it deletes the background)                                                                           |

Background files never appear in `GET /files`.

## Profile pictures

A member's profile picture is a file ([files](../../../files/README.md#profile-pictures)), set and removed through the [workspaces resource](../workspaces/README.md#member-pictures). Every member of its workspace reads it and its `avatar` renditions here; nobody uploads to it or deletes it here (`404`), and the listing leaves it out.

## Endpoints

| Method | Path                                  | Auth                                                                  | Status    | Description                          |
|--------|---------------------------------------|-----------------------------------------------------------------------|-----------|--------------------------------------|
| GET    | `/files`                              | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200/206` | List/search the workspace's files    |
| POST   | `/files`                              | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `201`     | Register a file ahead of its upload  |
| GET    | `/files/{id}`                         | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`     | Get a file's metadata and renditions |
| PUT    | `/files/{id}/content`                 | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`     | Upload a registered file's content   |
| GET    | `/files/{id}/content`                 | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`     | Download a file's content            |
| PUT    | `/files/uploads/{token}`              | Upload link token only ([`MaybeAuthenticatedUser`](../../middlewares/auth/README.md)) | `200` | Upload a registered file's content through an upload link |
| GET    | `/files/{id}/variants/{kind}/{width}` | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`     | Download a generated rendition       |
| DELETE | `/files/{id}`                         | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `204`     | Delete a file and its renditions     |

## Uploading

```
POST /files
{"name": "picture.png", "mime_type": "image/png", "size": 51234}
  -> 201 {"id": "...", "status": "pending", "size": 51234, ...}

PUT /files/{id}/content
<raw bytes>
  -> 200 {"id": "...", "status": "ready", "size": 51234, "checksum": "...", "width": 1920, "height": 1080, "variants": [...]}
```

`width` and `height` are the original image's pixel dimensions. They are only present once an image has been uploaded and decoded, and are omitted for anything else. Document `image` blocks require them.

Everything cheap — name, media type, size ceiling, quota — is checked by the `POST`, so a client learns it will be refused before spending bandwidth on the body.

## POST / — Register a file

| Field        | Source | Type     | Required | Description                                                         |
|--------------|--------|----------|----------|---------------------------------------------------------------------|
| `name`       | body   | `string` | yes      | File display name (1-255 chars)                                     |
| `mime_type`  | body   | `string` | yes      | Declared media type of the content (1-255 chars)                    |
| `size`       | body   | `int64`  | yes      | Announced size in bytes, reserved against the quota                 |
| `chat`       | body   | `IDV7`   | no       | Chat the file is for (see [Chat files](#chat-files))                |
| `background` | body   | `bool`   | no       | A call background image (see [Call backgrounds](#call-backgrounds)) |

| Status | Condition                                               |
|--------|---------------------------------------------------------|
| `403`  | Workspace storage quota is reached                      |
| `413`  | Announced size exceeds `files.max_upload_size`          |
| `415`  | Media type is refused by the allowlist or the deny list |
| `503`  | No storage backend is available to hold the file        |

## PUT /{id}/content — Upload content

The raw bytes are sent as the request body — **not** as JSON and not as `multipart/form-data`. The route is registered without `WithDecodeBody()`, so the generated input parser leaves the body alone and the handler streams it straight off the request.

| Field | Source | Type   | Required | Description            |
|-------|--------|--------|----------|------------------------|
| `id`  | path   | `IDV7` | yes      | Identifier of the file |

| Status | Condition                                                             |
|--------|-----------------------------------------------------------------------|
| `404`  | No such file in this workspace                                        |
| `409`  | The file already has its content                                      |
| `413`  | Body exceeds `files.max_upload_size`                                  |
| `415`  | Content sniffs as a refused type, or contradicts an image declaration |

Nothing in the transport layer caps the body: the domain re-reads the instance ceiling and stops one byte past it, which keeps the limit in a single place and lets an oversized upload be refused with the right error rather than a truncated read.

## PUT /uploads/{token} — Upload content through an upload link

An app given an upload link (MCP tool `create_upload`, see [mcp](../../../mcp/README.md)) sends the raw bytes there, as with `PUT /{id}/content`. The token is the only credential: it names the file and the size it declared, and is signed by the server ([upload links](../../../files/README.md#upload-links)). The body is checked like any upload's, and may not pass the declared size. A file takes its content once, so the link works once.

| Field   | Source | Type     | Required | Description               |
|---------|--------|----------|----------|---------------------------|
| `token` | path   | `string` | yes      | Token of the upload link  |

| Status | Condition                                                             |
|--------|-----------------------------------------------------------------------|
| `404`  | Token invalid or expired, or its file gone                            |
| `409`  | The file already has its content                                      |
| `413`  | Body exceeds the declared size or `files.max_upload_size`             |
| `415`  | Content sniffs as a refused type, or contradicts an image declaration |

## GET /{id}/content — Download content

Streams the stored bytes. Responses carry `X-Content-Type-Options: nosniff` and a `Content-Disposition` of `attachment` for everything except raster images (`image/avif`, `image/gif`, `image/jpeg`, `image/png`, `image/webp`), which may be served `inline` so `<img>` tags work. SVG is excluded: it is an image that can script.

| Field | Source | Type   | Required | Description            |
|-------|--------|--------|----------|------------------------|
| `id`  | path   | `IDV7` | yes      | Identifier of the file |

Returns `409 Conflict` when the file is still `pending`.

Content never changes once uploaded, so it is sent with `Cache-Control: private, max-age=31536000, immutable` and an `ETag` (its SHA-256); a request whose `If-None-Match` holds that tag gets `304 Not Modified` without the bytes.

## GET /{id}/variants/{kind}/{width} — Download a rendition

| Field   | Source | Type     | Required | Description                                                                     |
|---------|--------|----------|----------|---------------------------------------------------------------------------------|
| `id`    | path   | `IDV7`   | yes      | Identifier of the file                                                          |
| `kind`  | path   | `string` | yes      | Rendition kind: `thumbnail`, or `avatar` for a profile picture (64, 128 or 256) |
| `width` | path   | `int32`  | yes      | Width of the rendition in pixels                                                |

Returns `404 Not Found` when the file has no rendition of that kind and width. Renditions are cached like content: `Cache-Control: private, max-age=31536000, immutable`, an `ETag` (the rendition's identifier), and `304 Not Modified` on a matching `If-None-Match`.

## GET / — List files

| Field       | Source | Type     | Required | Description                                   |
|-------------|--------|----------|----------|-----------------------------------------------|
| `name`      | query  | `string` | no       | Partial match on file name (case-insensitive) |
| `mime`      | query  | `string` | no       | Media-type prefix, e.g. `image/`              |
| `status`    | query  | `string` | no       | Restrict to `pending` or `ready`              |
| `order_asc` | query  | `bool`   | no       | List oldest first instead of newest           |

Supports pagination via the `Range` header. Renditions are omitted from the listing — fetching them means one query per file, which is not worth it for a page of results. A client that needs them asks for the file itself.

## DELETE /{id} — Delete a file

Removes the file, its renditions and their bytes, refunding the storage counter. Returns `204 No Content`.

## Timeouts

The content routes (and the upload link route) set a 30-minute route timeout. Streaming happens *after* the handler returns, so the route timeout — not the read timeout — is what bounds a transfer.

## Integrations

Integration tokens reach these routes only, as the integration's bot (see [Integration scopes](../../route/README.md#integration-scopes)); every other route refuses them (`403 IntegrationScope`). The routes open to any integration check the scope by the file: a profile picture needs none, a chat file `chats:read`, any other file `files:read`; a call background is refused. A bot writes (content, deletion) only the files it uploaded, a chat file with `chats:write` too; it cannot upload a call background, and uploads a chat file with `chats:write`.

| Method | Path                                  | Scope         |
|--------|---------------------------------------|---------------|
| GET    | `/files`                              | `files:read`  |
| GET    | `/files/{id}`                         | `*`           |
| GET    | `/files/{id}/content`                 | `*`           |
| GET    | `/files/{id}/variants/{kind}/{width}` | `*`           |
| POST   | `/files`                              | `files:write` |
| PUT    | `/files/{id}/content`                 | `files:write` |
| DELETE | `/files/{id}`                         | `files:write` |

## Dependencies

| Dependency                          | Description                            |
|-------------------------------------|----------------------------------------|
| [`Files`](../../../files/README.md) | File lifecycle, content and renditions |
| [`Chats`](../../../chats/README.md) | Chat file rules                        |
| `*zap.Logger`                       | Structured logging                     |

## fx integration

```go
fx.New(
    files.Module,
    // ...
)
```
