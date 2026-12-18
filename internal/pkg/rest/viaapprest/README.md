# viaapprest

What REST resources (and the [MCP server](../../mcp/README.md)) share about the AI apps content was written with (see [viaapp](../../viaapp/README.md)): the `ViaAppOutput` schema, and the URL of the app's current logo. Used by the projects, documents, chats and calendars resources, so every `via_app`, `created_via_app` and `updated_via_app` field has the same schema.

## Outputs

| Type           | Holds                                                                                                                |
|----------------|----------------------------------------------------------------------------------------------------------------------|
| `ViaAppOutput` | `id` (the app's OAuth client, null once it is deleted), `name` (when the content was written), `logo_uri` (nullable) |

All three fields are always present. The fields holding it are nullable: null when a member wrote the content.

`logo_uri` is the one of the OAuth outputs: `<public URL>/oauth/clients/{id}/logo?v=<the first 16 characters of the logo's hash>` (`ClientLogoURI`), null when the app has no usable logo.

## Resolver

| Method    | Does                                                                                                            |
|-----------|-----------------------------------------------------------------------------------------------------------------|
| `Mark`    | The mark of the writes made with a client, with its logo URL from the hash given (for the MCP server)           |
| `Outputs` | The outputs of marks, in their order (nil for none), with the apps' current logos, read at once for all of them |

Stored marks only hold the app's client and name: `Outputs` reads the hashes of the logos of their apps, and keeps them in memory for `LogoCacheTTL` (1 minute), apps without a logo included. A failed read leaves the logos out, and is not cached.

The live chat event is built from the message just written, with the mark of the context: its `logo_uri` is the one of when the message was sent.

## Dependencies

| Interface | Provided by                      |
|-----------|----------------------------------|
| `Logos`   | [`oauth`](../../oauth/README.md) |
