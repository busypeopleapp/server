package mails

import (
	"context"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// SessionsEndedByAdmin returns the mail telling a user that an admin
// signed them out: an instance admin of every session without workspace,
// an admin of the workspace of their sessions in it.
func SessionsEndedByAdmin(_ context.Context, user users.User, workspace types.NullIDV7) (*mailing.Message, error) {
	l := user.Locale()
	lead := l.GetD(EMAILS_DOMAIN, "An administrator signed you out on all your devices. Sign in again to go on.")
	if workspace.Valid {
		lead = l.GetD(
			EMAILS_DOMAIN,
			"An administrator of your workspace signed you out of it on all your devices. Sign in again to go on.",
		)
	}
	msg := securityMail(l, user, workspace, "sessions_ended_by_admin",
		l.GetDC(EMAILS_DOMAIN, "preview_text", "An administrator signed you out"),
		l.GetD(EMAILS_DOMAIN, "An administrator signed you out"),
		lead,
		l.GetD(EMAILS_DOMAIN, "If you do not know why, contact your administrator."),
	)
	msg.Data.Help = helpCannotSignIn(l)
	return msg, nil
}
