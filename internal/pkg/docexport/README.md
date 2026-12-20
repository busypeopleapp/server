# docexport

Renders documents, as ProseMirror JSON, for export. It is pure: callers load the content, resolve the names of what it references (`Labels`, by id) and gather the comment threads.

| Function | Description                                                                                                                                                                            |
|----------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `HTML`   | A standalone HTML page, with a stylesheet; texts are escaped, links keep the targets the schema accepted. It is also the input of PDF conversion ([gotenberg](../gotenberg/README.md)) |
| `DOCX`   | A Word file (OOXML): title, headings, paragraphs, lists as indented paragraphs with their bullet, number or checkbox, quotes, code, tables, links (relationships) and emphasis         |

| Function         | Description                                                                                                                                                         |
|------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `DiagramSources` | The sources of a content's Mermaid diagrams, once each, in order                                                                                                    |
| `MathML`         | LaTeX as MathML, display or inline, rebuilt from an allowlist (see below); false when it is not valid LaTeX. [renders](../renders/README.md) draws formulas from it |
| `LocaleNames`    | The `Names` of block kinds in a reader's language                                                                                                                   |
| `LocaleDates`    | The `Dates` of a reader: their language's long formats, in their time zone (UTC without one)                                                                        |

Both can start with a table of contents (`TableOfContents`) and end with the comment threads as endnotes (`Comments`, titled `CommentsTitle`). A thread with a quote shows it; a thread on a whole block (`Thread.Block`, its id) shows the block's kind and title, alt text, file name or start of text, like `Diagram “Flow”`; a thread on the whole page shows the `NameThreadOnPage` name. To-dos start their first line with their checkbox (☑ or ☐).

Mentions show `@` and their label. A custom emoji shows its image in HTML (inline at the text's height, from `Emoji`, by shortcode, see `EmojiShortcodes`), else its `:shortcode:`, as always in DOCX. Dates follow `Dates`, the reader's formats and time zone: a date mention without a time shows its day (`Day`); one with a time and a zone is moved to the reader's zone (`Location`), one without a zone is shown as written (`Moment`); comment times and the export's date (the footer) are moments in the reader's zone. Without `Dates`, they are ISO 8601, in UTC.

Images show the content the caller read for their file (`Images`, by file id, see `ImageFiles`): in HTML inline as a data URI at their display width (`displayWidth`, else their width; read from the image when the block has no size), their title as caption; in DOCX as a picture (PNG, JPEG or GIF; stored once per file, scaled down to the page width), their title below. An image without content, or in a type Word does not show (WebP, AVIF), shows as a box like the embeds below.

Embeds, widgets and attachments are not rendered, since exports do not fetch their data: HTML shows a dashed box with the kind's name in bold and what it shows (`Project tasks Launch`), DOCX a label (`[Project tasks: Launch]`). Kind names come from `Names`, by node type or widget kind, in the reader's language (the key itself when missing).

Math blocks and inline formulas come as MathML in HTML, which browsers and Gotenberg's Chromium draw: LaTeX is converted by [treeblood](https://github.com/wyatt915/treeblood), and its output rebuilt from an allowlist of MathML elements and attributes, so nothing in the LaTeX (`\text{<img ...>}`, `\color{" onload="...}`) becomes HTML. LaTeX it cannot convert stays code. DOCX shows the LaTeX as code.

Code blocks, math blocks, tables, diagrams and widgets with a title or a description come as a figure: the title in bold above, the description as caption below (in italics in DOCX).

Mermaid diagrams show the PNG image the caller drew for their source (`Diagrams`, drawn at `DiagramScale`, twice their display size): inline as a data URI in HTML, as a picture in DOCX (stored once per source, scaled down to the page width). The image's alternative text is the description, else the title. A diagram without a valid PNG image shows its source as code instead. The caller draws them with [mermaid](../mermaid/README.md).

## Dependencies

None.
