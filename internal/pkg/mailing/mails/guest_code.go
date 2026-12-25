package mails

import (
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// GuestCodeData is a one-time code for someone without an account.
type GuestCodeData struct {
	Email     string
	Code      string
	ExpiresAt time.Time
	// Call tells the code opens a call, not a page.
	Call bool
}

// GuestCode returns the mail giving someone without an account the
// one-time code that opens what they were invited to.
func GuestCode(l i18n.Locale, workspace workspaces.Workspace, c GuestCodeData) *mailing.Message {
	help := helpGuestPage(l)
	if c.Call {
		help = helpGuestCall(l)
	}
	data := completeMailVars(l, mailing.MessageData{
		Layout:      mailing.LayoutPass,
		PreviewText: l.GetDC(EMAILS_DOMAIN, "preview_text", "Your code to open an invitation"),
		Workspace:   header(workspace),
		Label:       l.GetD(EMAILS_DOMAIN, "Code"),
		Title:       c.Code,
		Lead:        l.GetD(EMAILS_DOMAIN, "Enter this code in the page you opened. It works for 10 minutes, once."),
		Notes: []string{
			l.GetD(EMAILS_DOMAIN, "Never give this code to anyone: nobody from the workspace will ask for it."),
			l.GetD(EMAILS_DOMAIN, "If you did not ask for this code, please ignore this email."),
		},
		Help: help,
	})
	return &mailing.Message{
		Template:  "guest_code",
		Address:   c.Email,
		Workspace: workspace.NullID(),
		// @gettext:%s is the workspace's name
		Subject:    l.GetD(EMAILS_DOMAIN, "Your code to open an invitation from %s", workspace.Name()),
		Data:       &data,
		Expiration: c.ExpiresAt,
	}
}
