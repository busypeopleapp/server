package exports

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"html/template"
	"strings"

	"busypeople.tech/server/internal/pkg/docexport"
)

// indexPage is the archive's index.html: what it holds, with links.
var indexPage = template.Must(template.New("index").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>
body { font-family: system-ui, sans-serif; max-width: 48rem; margin: 2rem auto; padding: 0 1rem; color: #1f2937; }
h1 { font-size: 1.5rem; }
p { color: #4b5563; }
table { border-collapse: collapse; width: 100%; }
th, td { text-align: left; padding: .5rem; border-bottom: 1px solid #e5e7eb; vertical-align: top; }
td.count { text-align: right; white-space: nowrap; color: #6b7280; }
</style>
</head>
<body>
<h1>{{.Title}}</h1>
<p>{{.Lead}}</p>
<table>
<thead><tr><th>{{.FileLabel}}</th><th>{{.AboutLabel}}</th><th>{{.CountLabel}}</th></tr></thead>
<tbody>
{{range .Entries}}<tr><td><a href="{{.Path}}">{{.Path}}</a></td><td>{{.About}}</td><td class="count">{{.Count}}</td></tr>
{{end}}</tbody>
</table>
<p>{{.Notes}}</p>
</body>
</html>
`))

// indexEntry is a file in the index, its count written out.
type indexEntry struct {
	Path, About, Count string
}

// index writes index.html and README.txt: what the archive holds, for
// whom, from where and when, in its reader's language.
func (a *archive) index(_ context.Context) error {
	dates := docexport.LocaleDates(a.loc, a.reader.TimeZone())
	at := a.now
	if dates.Location != nil {
		at = at.In(dates.Location)
	}
	title := a.loc.Get(`Your data in "%s"`, a.export.WorkspaceName)
	if a.export.User != a.export.RequestedBy {
		title = a.loc.Get(`A member's data in "%s"`, a.export.WorkspaceName)
	}
	lead := a.loc.Get("Exported on %s. JSON files are for other software; pages open in a browser.", dates.Moment(at))
	notes := a.loc.Get(
		"Other people are left out: their names and content. Chats, projects and pages keep their names, to place each item. Keep this archive safe: it holds personal data.",
	)

	entries := make([]indexEntry, 0, len(a.entries))
	var text strings.Builder
	fmt.Fprintf(&text, "%s\n\n%s\n\n", title, lead)
	for _, e := range a.entries {
		count := ""
		if e.count >= 0 {
			count = a.loc.GetN("%d item", "%d items", e.count, e.count)
		}
		entries = append(entries, indexEntry{Path: e.path, About: e.about, Count: count})
		fmt.Fprintf(&text, "%-20s %s", e.path, e.about)
		if count != "" {
			fmt.Fprintf(&text, " (%s)", count)
		}
		text.WriteString("\n")
	}
	fmt.Fprintf(&text, "\n%s\n", notes)

	var page bytes.Buffer
	if err := indexPage.Execute(&page, map[string]any{
		"Lang": a.loc.Language(), "Title": title, "Lead": lead, "Notes": notes, "Entries": entries,
		"FileLabel": a.loc.Get("File"), "AboutLabel": a.loc.Get("Content"), "CountLabel": a.loc.Get("Items"),
	}); err != nil {
		return fmt.Errorf("failed to write the index: %w", err)
	}
	for path, data := range map[string][]byte{"index.html": page.Bytes(), "README.txt": []byte(text.String())} {
		w, err := a.create(path, zip.Deflate)
		if err != nil {
			return err
		}
		if _, err = w.Write(data); err != nil {
			return fmt.Errorf("failed to write %s: %w", path, err)
		}
	}
	return nil
}
