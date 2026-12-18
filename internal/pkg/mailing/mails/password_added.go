package mails

import (
	"context"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// PasswordAdded returns the mail telling a user who signed in only with an
// identity provider or a directory that a password was added to their
// account.
func PasswordAdded(_ context.Context, user users.User, workspace types.NullIDV7) (*mailing.Message, error) {
	l := user.Locale()
	return securityMail(l, user, workspace, "password_added",
		l.GetDC(EMAILS_DOMAIN, "preview_text", "A password was added to your account"),
		l.GetD(EMAILS_DOMAIN, "A password was added to your account"),
		l.GetD(EMAILS_DOMAIN, "You can now also sign in with your email address and this password."),
		l.GetD(
			EMAILS_DOMAIN,
			"If you did not do this, change your password right away and check the sign-in methods of your profile.",
		),
	), nil
}
