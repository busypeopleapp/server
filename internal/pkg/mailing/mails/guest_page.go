package mails

import (
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// GuestPage is an invitation of someone without an account to a page.
type GuestPage struct {
	Email string
	// Token is the secret of their link.
	Token   string
	Inviter string
	// Page is the page's name, empty for none.
	Page string
	// CanApprove tells they may approve the page.
	CanApprove bool
	ExpiresAt  time.Time
	// Zone is the time zone ExpiresAt is told in: the workspace's, else
	// that of who invites: theirs is not known.
	Zone *time.Location
}

// GuestPageInvitation returns the mail inviting someone without an account
// to open a page, with their link, until it expires. It is in the language
// of `l`, the inviter's.
func GuestPageInvitation(l i18n.Locale, workspace workspaces.Workspace, p GuestPage) *mailing.Message {
	page := p.Page
	if page == "" {
		page = l.GetDC(EMAILS_DOMAIN, "page without a name", "Untitled")
	}
	// @gettext:%s is the name of who invites
	lead := l.GetD(EMAILS_DOMAIN, "%s invites you to read this page.", p.Inviter)
	if p.CanApprove {
		// @gettext:%s is the name of who invites
		lead = l.GetD(EMAILS_DOMAIN, "%s invites you to read this page, and to approve it.", p.Inviter)
	}
	data := completeMailVars(l, mailing.MessageData{
		Layout:      mailing.LayoutPass,
		PreviewText: l.GetDC(EMAILS_DOMAIN, "preview_text", "You are invited to read a page"),
		Workspace:   header(workspace),
		Label:       l.GetD(EMAILS_DOMAIN, "Invitation"),
		Title:       page,
		Lead:        lead,
		Facts: []mailing.MessageFact{
			{Label: l.GetD(EMAILS_DOMAIN, "From"), Value: p.Inviter},
			{
				Label: l.GetD(
					EMAILS_DOMAIN,
					"Valid until",
				),
				Value: i18n.FormatDateIn(l, p.ExpiresAt, l.ShortDateTime(), p.Zone),
				Mono:  true,
			},
		},
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Open the page"),
			Link: withLocale("/guest/page", l) + "#t=" + p.Token,
		},
		Notes: []string{
			l.GetD(EMAILS_DOMAIN, "You need no account. This link is yours: please do not forward it."),
			l.GetD(EMAILS_DOMAIN, "If you do not expect this invitation, please ignore this email."),
		},
		Help: helpGuestPage(l),
	})
	return &mailing.Message{
		Template:  "guest_page_invitation",
		Address:   p.Email,
		Workspace: workspace.NullID(),
		// @gettext:%s are the name of who invites and the page's name
		Subject:    l.GetD(EMAILS_DOMAIN, `%s invites you to read "%s"`, p.Inviter, page),
		Data:       &data,
		Expiration: p.ExpiresAt,
	}
}
