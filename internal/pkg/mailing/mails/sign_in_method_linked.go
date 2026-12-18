package mails

import (
	"context"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// SignInMethodLinked returns the mail telling a user that a new way to
// sign in, named method (a provider, a workspace's identity provider), was
// linked to their account.
func SignInMethodLinked(
	_ context.Context,
	user users.User,
	workspace types.NullIDV7,
	method string,
) (*mailing.Message, error) {
	l := user.Locale()
	return securityMail(l, user, workspace, "sign_in_method_linked",
		l.GetDC(EMAILS_DOMAIN, "preview_text", "A new sign-in method was linked to your account"),
		l.GetD(EMAILS_DOMAIN, "A new sign-in method was linked to your account"),
		// @gettext:%s is the name of a sign-in method: Google, or a workspace's identity provider
		l.GetD(EMAILS_DOMAIN, "You can now sign in with %s.", method),
		l.GetD(
			EMAILS_DOMAIN,
			"If you did not do this, remove it from your profile and change your password right away.",
		),
	), nil
}
