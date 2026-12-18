package mails

import (
	"context"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// MFAReset returns the mail telling a user that an instance admin removed
// their second factors.
func MFAReset(_ context.Context, user users.User) (*mailing.Message, error) {
	l := user.Locale()
	return securityMail(l, user, types.NullIDV7{}, "mfa_reset",
		l.GetDC(EMAILS_DOMAIN, "preview_text", "Your second factors were removed"),
		l.GetD(EMAILS_DOMAIN, "Your second factors were removed"),
		l.GetD(
			EMAILS_DOMAIN,
			"An administrator removed the second factors of your account, its recovery codes and trusted browsers. Add a second factor again from your profile.",
		),
		l.GetD(EMAILS_DOMAIN, "If you did not ask for this, contact your administrator right away."),
	), nil
}
