package mails

import (
	"context"
	"fmt"
	"net/url"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// NewUserConfirm returns the new account email validation mail message.
func NewUserConfirm(
	ctx context.Context,
	l i18n.Locale,
	auth Auth,
	user users.User,
	workspace types.NullIDV7,
	tx ...pgx.Tx,
) (*mailing.Message, error) {
	tok, expires, err := auth.GetOneTimeToken(ctx, user.ID(), "confirm", tx...)
	if err != nil {
		return nil, fmt.Errorf("failed to get one time token: %w", err)
	}

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(
			EMAILS_DOMAIN,
			"preview_text",
			"Confirm your email address to validate your BusyPeople account",
		),
		Title: l.GetD(EMAILS_DOMAIN, "Confirm your email address"),
		Lead: l.GetD(
			EMAILS_DOMAIN,
			"Someone created a BusyPeople account with this email address. Confirm it to finish creating the account.",
		),
		Facts: []mailing.MessageFact{
			{Label: l.GetD(EMAILS_DOMAIN, "Account"), Value: user.Email(), Mono: true},
			{
				Label: l.GetD(EMAILS_DOMAIN, "Valid until"),
				Value: i18n.FormatDateIn(l, expires, l.LongDateTime(), userLocation(user)),
			},
		},
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Create my account"),
			Link: withLocale(fmt.Sprintf("/signup-complete/%s", url.PathEscape(tok)), l),
		},
		Notes: []string{
			l.GetD(EMAILS_DOMAIN, "If you think this is an error, please ignore this email."),
		},
		Help: helpWhatIs(l),
	})
	return &mailing.Message{
		Template:   "new_user_confirm",
		Recipient:  user.ID(),
		Workspace:  workspace,
		Subject:    l.GetD(EMAILS_DOMAIN, "Complete your signup"),
		Data:       &data,
		Expiration: expires,
	}, nil
}
