package mails

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// InstanceAdminRevoked returns the mail message notifying a user that their
// instance administrator privileges have been revoked. The user keeps any
// workspace memberships they previously held.
func InstanceAdminRevoked(
	_ context.Context,
	user users.User,
) (*mailing.Message, error) {
	l := user.Locale()

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(
			EMAILS_DOMAIN,
			"preview_text",
			"You are no longer an instance administrator",
		),
		Title: l.GetD(EMAILS_DOMAIN, "You are no longer an instance administrator"),
		Lead:  l.GetD(EMAILS_DOMAIN, "You still have access to the workspaces you are a member of."),
		Notes: []string{
			l.GetD(
				EMAILS_DOMAIN,
				"If you think this is an error, please contact another instance administrator.",
			),
		},
		Help: helpWorkspaces(l),
	})
	return &mailing.Message{
		Template:   "instance_admin_revoked",
		Recipient:  user.ID(),
		Workspace:  types.NullIDV7{},
		Subject:    l.GetD(EMAILS_DOMAIN, "You are no longer an instance administrator"),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}
