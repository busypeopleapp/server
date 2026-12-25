package mails

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// AccountActivated returns the mail confirming an invited person set their
// password: their account is active and they can sign in.
func AccountActivated(
	_ context.Context,
	user users.User,
	workspace types.NullIDV7,
) (*mailing.Message, error) {
	l := user.Locale()

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(EMAILS_DOMAIN, "preview_text", "Your BusyPeople account is ready"),
		Title:       l.GetD(EMAILS_DOMAIN, "Your account is ready"),
		Lead:        l.GetD(EMAILS_DOMAIN, "Your password is set. Sign in with your email address and this password."),
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Sign in"),
			Link: "/",
		},
		Notes: []string{
			l.GetD(
				EMAILS_DOMAIN,
				"If you did not set this password, reset it right away from the sign-in page.",
			),
		},
		Help: helpGetSetUp(l),
	})
	return &mailing.Message{
		Template:   "account_activated",
		Recipient:  user.ID(),
		Workspace:  workspace,
		Subject:    l.GetD(EMAILS_DOMAIN, "Your account is ready"),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}
