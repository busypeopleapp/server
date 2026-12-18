package docexport

import (
	"strings"
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
)

// LocaleNames are the names of block kinds in the reader's language: they
// label what an export cannot render and what a comment thread is on.
func LocaleNames(loc i18n.Locale) map[string]string {
	return map[string]string{
		"paragraph":          loc.Get("Paragraph"),
		"heading":            loc.Get("Heading"),
		typeBlockquote:       loc.Get("Quote"),
		typeBulletList:       loc.Get("List"),
		"orderedList":        loc.Get("Numbered list"),
		"taskList":           loc.Get("To-do list"),
		"codeBlock":          loc.Get("Code"),
		"mathBlock":          loc.Get("Formula"),
		"diagram":            loc.Get("Diagram"),
		"table":              loc.Get("Table"),
		"image":              loc.Get("Image"),
		"attachment":         loc.Get("File"),
		typeCallout:          loc.Get("Callout"),
		typeDetails:          loc.Get("Toggle"),
		typeColumns:          loc.Get("Columns"),
		typeHorizontalRule:   loc.Get("Divider"),
		typeTableOfContents:  loc.Get("Table of contents"),
		"messageQuote":       loc.Get("Chat message"),
		"eventCard":          loc.Get("Event"),
		"pageLink":           loc.Get("Page"),
		"project.card":       loc.Get("Project"),
		"project.progress":   loc.Get("Project progress"),
		"project.taskCounts": loc.Get("Project task counts"),
		"project.taskList":   loc.Get("Project tasks"),
		"task.card":          loc.Get("Task"),
		"task.progress":      loc.Get("Task progress"),
		"task.taskList":      loc.Get("Subtasks"),
		NameThreadOnPage:     loc.Get("On the whole page"),
	}
}

// LocaleDates formats an export's dates in the reader's language and time
// zone (an IANA name; UTC when nil or unknown): days in the long format,
// moments in the long format without seconds.
func LocaleDates(loc i18n.Locale, zone *string) Dates {
	moment := strings.Replace(loc.LongDateTime(), ":05", "", 1)
	dates := Dates{
		Day:    func(t time.Time) string { return loc.FormatDate(t, loc.LongDate()) },
		Moment: func(t time.Time) string { return loc.FormatDate(t, moment) },
	}
	if zone != nil {
		if l, err := time.LoadLocation(*zone); err == nil {
			dates.Location = l
		}
	}
	return dates
}
