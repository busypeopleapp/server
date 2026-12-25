package mails

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// RecoverOTTUsage is the usage used in generated recover email OTT.
const RecoverOTTUsage = "recover"

// AccountRecover returns the account recovery mail message. It tells until
// when the link works in `zone`, the user's own time zone when nil.
func AccountRecover(
	ctx context.Context,
	auth Auth,
	user users.User,
	workspace types.NullIDV7,
	zone *time.Location,
	tx ...pgx.Tx,
) (*mailing.Message, error) {
	l := user.Locale()
	if zone == nil {
		zone = userLocation(user)
	}

	tok, expires, err := auth.GetOneTimeToken(ctx, user.ID(), RecoverOTTUsage, tx...)
	if err != nil {
		return nil, fmt.Errorf("failed to get one time token: %w", err)
	}

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(EMAILS_DOMAIN, "preview_text", "Recover your BusyPeople account"),
		Title:       l.GetD(EMAILS_DOMAIN, "Reset your password"),
		Lead:        l.GetD(EMAILS_DOMAIN, "We received a request to reset the password for your account."),
		Facts: []mailing.MessageFact{
			{Label: l.GetD(EMAILS_DOMAIN, "Account"), Value: user.Email(), Mono: true},
			{Label: l.GetD(EMAILS_DOMAIN, "Valid until"), Value: i18n.FormatDateIn(l, expires, l.LongDateTime(), zone)},
		},
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Reset my password"),
			Link: withLocale(fmt.Sprintf("/recover-3/%s", url.PathEscape(tok)), l),
		},
		Notes: []string{
			l.GetD(EMAILS_DOMAIN, "If you did not request a password reset, please ignore this email."),
		},
		Help: helpRecover(l),
	})
	return &mailing.Message{
		Template:   "account_recover",
		Recipient:  user.ID(),
		Workspace:  workspace,
		Subject:    l.GetD(EMAILS_DOMAIN, "Recover your account"),
		Data:       &data,
		Expiration: expires,
	}, nil
}
