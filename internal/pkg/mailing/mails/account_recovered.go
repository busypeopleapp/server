package mails

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// AccountRecovered returns the password changed confirmation mail message.
// It says whether the other sessions were signed out; when they were not,
// it links to the sessions list, on the host of the recovery (the
// workspace's, or the admin host without one).
func AccountRecovered(
	_ context.Context,
	user users.User,
	workspace types.NullIDV7,
	sessionsEnded bool,
) (*mailing.Message, error) {
	l := user.Locale()

	var sessions string
	var review *mailing.MessageDataLink
	if sessionsEnded {
		sessions = l.GetD(EMAILS_DOMAIN, "All your other sessions were signed out.")
	} else {
		sessions = l.GetD(
			EMAILS_DOMAIN,
			"Your other sessions are still signed in. Review them in Settings > Security.",
		)
		review = &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Review my sessions"),
			Link: "/preferences/security",
		}
	}

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(EMAILS_DOMAIN, "preview_text", "Your password has been changed"),
		Title:       l.GetD(EMAILS_DOMAIN, "Your password has been changed"),
		Lead:        l.GetD(EMAILS_DOMAIN, "The recovery link you previously received is now invalid."),
		Lines:       []string{sessions},
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Reset my password"),
			Link: "/recover-1",
		},
		Secondary: review,
		Notes: []string{
			l.GetD(
				EMAILS_DOMAIN,
				"If you did not make this change, reset your password right away to secure your account.",
			),
		},
		Help: helpProtectAccount(l),
	})
	return &mailing.Message{
		Template:   "account_recovered",
		Recipient:  user.ID(),
		Workspace:  workspace,
		Subject:    l.GetD(EMAILS_DOMAIN, "Your password has been changed"),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}
