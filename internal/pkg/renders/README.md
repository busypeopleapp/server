# renders

Draws as PNG images the content clients cannot show otherwise, such as the command line app in a terminal: diagrams and math, from their source. Each kind has its renderer, optional like the program or service behind it: without it, the kind is unavailable (`ErrUnavailable`). The documents exports draw their Mermaid diagrams through it, and `POST /documents/render` serves it to clients (see [documents resource](../rest/resources/documents/README.md#rendering)).

| Kind          | Source                              | Renderer                                                                                                                                                                                                                                       |
|---------------|-------------------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `mermaid`     | A `diagram` block of kind `mermaid` | [mermaid](../mermaid/README.md) (mermaid-cli): Mermaid's `default` or `dark` theme, the diagram's longest side at `Width` when given (`--size`), on the theme's background or transparent                                                      |
| `math`        | A `mathBlock`'s LaTeX               | LaTeX converted to MathML by [docexport](../docexport/README.md) (`MathML`), laid out by Chromium in a [gotenberg](../gotenberg/README.md) screenshot (`HTMLToPNG`, `Width` wide, 800 by default), cropped to the formula with 4 pixels around |
| `math_inline` | A `mathInline`'s LaTeX              | The same, in inline style                                                                                                                                                                                                                      |

Images are drawn at `Scale` (twice their display size), in a `Theme`: `light` (dark ink on white, the default) or `dark` (light ink on `#0d1117`), or on a transparent background (`Transparent`). A request is refused with `ErrUnknownKind` for another kind, `ErrInvalidRequest` for an empty source, one over 20,000 characters, or a width out of 100 to 4000 CSS pixels; a source its renderer cannot draw (invalid LaTeX, a diagram mermaid-cli refuses) is `ErrRender`.

Images are cached in the [cache store](../cachestore/README.md) for a day, under a hash of the kind, the options, the source and `revision`: change `revision` when a renderer draws differently. The cache store is in memory (Valkey), next to sessions and live state, and keeps values as JSON (base64, a third larger), so only images up to `MaxCachedSize` (256 KiB) are cached: a formula weighs a few KB, a diagram tens to hundreds; a larger one is drawn again on each request, and clients keep it (`Cache-Control`, `ETag`). Without a cache store, every request draws.

To add a kind (Excalidraw drawings), add it to the `Kind` enum, draw it in `draw`, tell whether it is set up in `available`, and add it to the `kind` values of `POST /documents/render`.

## Handler

| Method      | Description                                                                                        |
|-------------|----------------------------------------------------------------------------------------------------|
| `Render`    | Draws a `Request` (kind, source, options) as a PNG image, from the cache when it was drawn already |
| `Available` | The kinds this instance draws: mermaid with mermaid-cli, math with a Gotenberg service             |

## Dependencies

- `Mermaid`: [`mermaid`](../mermaid/README.md), mermaid-cli.
- `Screenshots`: [`gotenberg`](../gotenberg/README.md), screenshots of HTML pages.
- `cachestore.Storer`: [`cachestore`](../cachestore/README.md), the image cache.
- `*zap.Logger`: component logger.
