package docexport

import (
	"strings"
	"time"
)

// Dates formats the dates of an export for its reader. Unset functions
// write ISO 8601, in UTC without a Location.
type Dates struct {
	// Day formats a day (a date mention without a time).
	Day func(t time.Time) string
	// Moment formats a date and time.
	Moment func(t time.Time) string
	// Location is the reader's time zone: comments, the export's date and
	// date mentions with a zone are shown in it.
	Location *time.Location
}

// Keys of [Document.Names] beyond node types and widget kinds.
const (
	// NameThreadOnPage names a thread on the whole page.
	NameThreadOnPage = "thread.page"
)

// blockIDAttr is the attribute holding a top-level block's id.
const blockIDAttr = "busypeople.id"

// maxContextText is how much of a block's text a thread's context quotes.
const maxContextText = 80

// view is what renderers need beyond the content: the labels of what it
// references, the names of block kinds and the reader's dates.
type view struct {
	labels map[string]string
	names  map[string]string
	dates  Dates
}

// newView is the view of a document.
func newView(d Document) view {
	return view{labels: d.Labels, names: d.Names, dates: d.Dates}
}

// name is the name of a node type or widget kind; the key itself without
// a translation.
func (v view) name(key string) string {
	return orDefault(v.names[key], key)
}

// day formats a day.
func (v view) day(t time.Time) string {
	if v.dates.Day != nil {
		return v.dates.Day(t)
	}
	return t.Format(time.DateOnly)
}

// moment formats a date and time, in the reader's time zone.
func (v view) moment(t time.Time) string {
	if v.dates.Location != nil {
		return v.format(t.In(v.dates.Location))
	}
	return v.format(t.UTC())
}

// format formats a date and time as it is.
func (v view) format(t time.Time) string {
	if v.dates.Moment != nil {
		return v.dates.Moment(t)
	}
	return t.Format("2006-01-02 15:04")
}

// dateMention formats a date mention: its day, or its moment, moved to
// the reader's time zone when it has one (else followed by its own).
func (v view) dateMention(n node) string {
	date, clock, zone := stringAttr(n, "date"), stringAttr(n, "time"), stringAttr(n, "zone")
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return strings.TrimSpace(date + " " + clock)
	}
	if clock == "" {
		return v.day(day)
	}
	loc := time.UTC
	if zone != "" {
		if l, errZone := time.LoadLocation(zone); errZone == nil {
			loc = l
		}
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", date+" "+clock, loc)
	if err != nil {
		return date + " " + clock
	}
	switch {
	case zone == "":
		// A floating time: shown as written.
		return v.format(t)
	case v.dates.Location == nil:
		return v.format(t) + " " + zone
	}
	return v.moment(t)
}

// atom is the text of an inline atom: a mention, a date, a formula, a
// custom emoji.
func (v view) atom(n node) string {
	switch n.Type {
	case "mention":
		label := v.labels[stringAttr(n, "id")]
		if label == "" {
			label = stringAttr(n, "kind")
		}
		return "@" + label
	case "dateMention":
		return v.dateMention(n)
	case typeMathInline:
		return stringAttr(n, "latex")
	case typeCustomEmoji:
		return emojiText(n)
	}
	return ""
}

// embed is what stands for a block the export cannot render: the name of
// its kind and what it shows; false for another block.
func (v view) embed(n node) (string, string, bool) {
	switch n.Type {
	case typeImage:
		return v.name(n.Type), stringAttr(n, "alt"), true
	case "attachment":
		return v.name(n.Type), stringAttr(n, "name"), true
	case "pageLink":
		return v.name(n.Type), v.labels[stringAttr(n, "document")], true
	case typeWidget:
		return v.name(stringAttr(n, "kind")), v.labels[stringAttr(n, "target")], true
	case "messageQuote", "eventCard":
		return v.name(n.Type), "", true
	}
	return "", "", false
}

// embedText is an embed as text: `[kind: what]`, or `[kind]`.
func embedText(kind, detail string) string {
	if detail == "" {
		return "[" + kind + "]"
	}
	return "[" + kind + ": " + detail + "]"
}

// threadContext is what a thread without a quote is on: its block's kind
// and title (or text), or the whole page.
func (v view) threadContext(doc node, t Thread) string {
	if t.Block == "" {
		if t.Quote == "" {
			return v.names[NameThreadOnPage]
		}
		return ""
	}
	for _, n := range doc.Content {
		if stringAttr(n, blockIDAttr) != t.Block {
			continue
		}
		what := orDefault(stringAttr(n, keyTitle), orDefault(stringAttr(n, "alt"), stringAttr(n, "name")))
		if what == "" {
			if kind, detail, ok := v.embed(n); ok {
				return strings.TrimSpace(kind + " " + quoted(detail))
			}
			what = orDefault(stringAttr(n, "latex"), plain(n))
		}
		return strings.TrimSpace(v.name(n.Type) + " " + quoted(truncate(what, maxContextText)))
	}
	return ""
}

// quoted is s in quotes; empty for empty s.
func quoted(s string) string {
	if s == "" {
		return ""
	}
	return "“" + s + "”"
}

// truncate cuts s to n runes, with an ellipsis.
func truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if runes := []rune(s); len(runes) > n {
		return string(runes[:n]) + "…"
	}
	return s
}
