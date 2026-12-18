package mails

import (
	"context"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// SignInMethodUnlinked returns the mail telling a user that a way to sign
// in, named method, was removed from their account.
func SignInMethodUnlinked(
	_ context.Context,
	user users.User,
	workspace types.NullIDV7,
	method string,
) (*mailing.Message, error) {
	l := user.Locale()
	return securityMail(l, user, workspace, "sign_in_method_unlinked",
		l.GetDC(EMAILS_DOMAIN, "preview_text", "A sign-in method was removed from your account"),
		l.GetD(EMAILS_DOMAIN, "A sign-in method was removed from your account"),
		// @gettext:%s is the name of a sign-in method: Google, or a workspace's identity provider
		l.GetD(EMAILS_DOMAIN, "You can no longer sign in with %s.", method),
		l.GetD(
			EMAILS_DOMAIN,
			"If you did not do this, change your password right away and check the sign-in methods of your profile.",
		),
	), nil
}
