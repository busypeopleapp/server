package mails

import (
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// GuestCall is an invitation of someone without an account to a call going
// on.
type GuestCall struct {
	Email string
	// Token is the secret of their link.
	Token   string
	Inviter string
	// ExpiresAt is when the call ends at the latest.
	ExpiresAt time.Time
}

// GuestCallInvitation returns the mail inviting someone without an account
// to a call going on, with their link. It is in the language of `l`, the
// inviter's. The channel of the call is not named.
func GuestCallInvitation(l i18n.Locale, workspace workspaces.Workspace, c GuestCall) *mailing.Message {
	data := completeMailVars(l, mailing.MessageData{
		Layout:      mailing.LayoutPass,
		PreviewText: l.GetDC(EMAILS_DOMAIN, "preview_text", "You are invited to a call going on now"),
		Workspace:   header(workspace),
		Label:       l.GetD(EMAILS_DOMAIN, "Invitation"),
		Title:       l.GetD(EMAILS_DOMAIN, "Join the call"),
		// @gettext:%s is the name of who invites
		Lead: l.GetD(EMAILS_DOMAIN, "%s invites you to a call going on now.", c.Inviter),
		Facts: []mailing.MessageFact{
			{Label: l.GetD(EMAILS_DOMAIN, "From"), Value: c.Inviter},
			{Label: l.GetD(EMAILS_DOMAIN, "Valid until"), Value: l.GetD(EMAILS_DOMAIN, "The end of the call")},
		},
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Join the call"),
			Link: GuestCallLink(l, c.Token),
		},
		Notes: []string{
			l.GetD(EMAILS_DOMAIN, "You need no account. This link is yours: please do not forward it."),
			l.GetD(EMAILS_DOMAIN, "If you do not expect this invitation, please ignore this email."),
		},
	})
	data.ContactPreferences = mailing.MessageDataLink{}
	return &mailing.Message{
		Template:  "guest_call_invitation",
		Address:   c.Email,
		Workspace: workspace.NullID(),
		// @gettext:%s is the name of who invites
		Subject:    l.GetD(EMAILS_DOMAIN, "%s invites you to a call", c.Inviter),
		Data:       &data,
		Expiration: c.ExpiresAt,
	}
}

// GuestEventCall is the link to the call of an event of someone invited to
// it by email, who may join it from now on.
type GuestEventCall struct {
	Email string
	// Token is the secret of their link.
	Token   string
	Inviter string
	Title   string
	// When is the event's time, ready to read.
	When string
	// Repeats tells a series.
	Repeats bool
	// Calendar is the event as a calendar file, with the link.
	Calendar string
}

// GuestCallLink is the link to a call of someone without an account, of
// which `token` is the secret, relative to the workspace's address.
func GuestCallLink(l i18n.Locale, token string) string {
	return withLocale("/guest/call", l) + "#t=" + token
}

// GuestCallNote tells the link to a call, absolute, in the description of an
// event of a calendar file.
func GuestCallNote(l i18n.Locale, link string) string {
	return l.GetD(EMAILS_DOMAIN, "Join the call") + ": " + link + "\n\n" +
		l.GetD(EMAILS_DOMAIN, "You need no account. This link is yours: please do not forward it.")
}

// GuestEventCallInvitation returns the mail giving someone invited to an
// event by email their link to its call. It is in the language of `l`, the
// organizer's.
func GuestEventCallInvitation(l i18n.Locale, workspace workspaces.Workspace, c GuestEventCall) *mailing.Message {
	data := completeMailVars(l, mailing.MessageData{
		Layout:      mailing.LayoutPass,
		PreviewText: l.GetDC(EMAILS_DOMAIN, "preview_text", "You can join the call of an event"),
		Workspace:   header(workspace),
		Label:       l.GetD(EMAILS_DOMAIN, "Invitation"),
		Title:       l.GetD(EMAILS_DOMAIN, "Join the call"),
		// @gettext:%s are the name of who invites and the event title
		Lead: l.GetD(EMAILS_DOMAIN, `%s invites you to the call of "%s".`, c.Inviter, c.Title),
		Facts: []mailing.MessageFact{
			{Label: l.GetD(EMAILS_DOMAIN, "From"), Value: c.Inviter},
			{Label: l.GetD(EMAILS_DOMAIN, "When"), Value: c.When},
		},
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Join the call"),
			Link: GuestCallLink(l, c.Token),
		},
		Notes: []string{
			l.GetD(EMAILS_DOMAIN, "You need no account. This link is yours: please do not forward it."),
			l.GetD(EMAILS_DOMAIN, "If you do not expect this invitation, please ignore this email."),
		},
	})
	data.Calendar = c.Calendar
	if c.Repeats {
		data.Lines = []string{l.GetD(EMAILS_DOMAIN, "It repeats: the same link opens each call.")}
	}
	data.ContactPreferences = mailing.MessageDataLink{}
	return &mailing.Message{
		Template:  "guest_event_call_invitation",
		Address:   c.Email,
		Workspace: workspace.NullID(),
		// @gettext:%s is the event title
		Subject:    l.GetD(EMAILS_DOMAIN, `Call of "%s"`, c.Title),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}
}
