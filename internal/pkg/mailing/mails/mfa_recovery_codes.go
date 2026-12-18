package mails

import (
	"context"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// MFARecoveryCodes returns the mail telling a user that their recovery
// codes were replaced by new ones.
func MFARecoveryCodes(
	_ context.Context,
	user users.User,
	workspace types.NullIDV7,
) (*mailing.Message, error) {
	l := user.Locale()
	return securityMail(l, user, workspace, "mfa_recovery_codes",
		l.GetDC(EMAILS_DOMAIN, "preview_text", "Your recovery codes were replaced"),
		l.GetD(EMAILS_DOMAIN, "Your recovery codes were replaced"),
		l.GetD(EMAILS_DOMAIN, "Your previous recovery codes no longer work."),
		l.GetD(EMAILS_DOMAIN, "If you did not do this, change your password right away."),
	), nil
}
