package mailing

import (
	"fmt"
	ht "html/template"
	"strings"
	tt "text/template"

	"github.com/wneessen/go-mail"

	"busypeople.tech/server/internal/pkg/mailing/templates"
)

// CalendarFile is the name of the calendar file of a mail about an event.
const CalendarFile = "invite.ics"

// calendarContentType is the type of the calendar file. PUBLISH: the
// reader's app adds the event. With REQUEST it would show answer buttons
// of its own, whose answers go by mail, which nobody receives.
const calendarContentType mail.ContentType = "text/calendar; charset=utf-8; method=PUBLISH"

// Envelope is who a mail is from and to.
type Envelope struct {
	// ID is the message's id, without the angle brackets.
	ID          string
	FromName    string
	FromAddress string
	To          string
	Subject     string
}

// Compose builds the mail to send: the text and the HTML rendered from its
// data, whose links are absolute, and its calendar file.
func Compose(e Envelope, data *MessageData) (*mail.Msg, error) {
	m := mail.NewMsg(
		mail.WithCharset("UTF-8"),
		mail.WithEncoding(mail.EncodingQP),
	)
	m.SetMessageIDWithValue(e.ID)
	if err := m.FromFormat(e.FromName, e.FromAddress); err != nil {
		return nil, fmt.Errorf("failed to set from address: %w", err)
	}
	if err := m.AddToFormat(e.To, e.To); err != nil {
		return nil, fmt.Errorf("failed to set to address: %w", err)
	}
	m.Subject(e.Subject)

	// RFC 2046: in multipart/alternative, parts are ordered least-to-most preferred.
	// Text must be set first (as the primary body), then HTML added as an alternative,
	// so email clients render HTML by default and fall back to plain text.
	txtTmpl, err := tt.New("text.tpl").Funcs(templates.Funcs()).ParseFS(templates.FS, "text.tpl")
	if err != nil {
		return nil, fmt.Errorf("failed to parse text template: %w", err)
	}
	if err = m.SetBodyTextTemplate(txtTmpl, data); err != nil {
		return nil, fmt.Errorf("failed to execute text template: %w", err)
	}

	htmlTmpl, err := ht.New("html.tpl").Funcs(templates.Funcs()).ParseFS(templates.FS, "html.tpl")
	if err != nil {
		return nil, fmt.Errorf("failed to parse HTML template: %w", err)
	}
	if err = m.AddAlternativeHTMLTemplate(htmlTmpl, data); err != nil {
		return nil, fmt.Errorf("failed to execute HTML template: %w", err)
	}
	// The logo, shown by `cid:` so that mail clients show it without
	// loading remote images.
	if err = m.EmbedFromEmbedFS(templates.Logo, &templates.FS); err != nil {
		return nil, fmt.Errorf("failed to embed the logo: %w", err)
	}

	if data.Calendar != "" {
		if err = m.AttachReader(
			CalendarFile,
			strings.NewReader(data.Calendar),
			mail.WithFileContentType(calendarContentType),
		); err != nil {
			return nil, fmt.Errorf("failed to attach the calendar file: %w", err)
		}
	}
	return m, nil
}
