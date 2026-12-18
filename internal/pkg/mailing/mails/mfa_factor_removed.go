package mails

import (
	"context"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// MFAFactorRemoved returns the mail telling a user that a second factor,
// named factor, was removed from their account.
func MFAFactorRemoved(
	_ context.Context,
	user users.User,
	workspace types.NullIDV7,
	factor string,
) (*mailing.Message, error) {
	l := user.Locale()
	return securityMail(l, user, workspace, "mfa_factor_removed",
		l.GetDC(EMAILS_DOMAIN, "preview_text", "A second factor was removed from your account"),
		l.GetD(EMAILS_DOMAIN, "A second factor was removed from your account"),
		// @gettext:%s is the name the user gave their authenticator app or security key
		l.GetD(EMAILS_DOMAIN, `"%s" no longer confirms your sign-ins.`, factor),
		l.GetD(
			EMAILS_DOMAIN,
			"If you did not do this, change your password right away and check the second factors of your profile.",
		),
	), nil
}
