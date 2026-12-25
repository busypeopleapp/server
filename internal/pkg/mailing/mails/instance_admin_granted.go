package mails

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// InstanceAdminGranted returns the mail message notifying a user that they
// have been granted instance administrator privileges.
func InstanceAdminGranted(
	_ context.Context,
	user users.User,
) (*mailing.Message, error) {
	l := user.Locale()

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(
			EMAILS_DOMAIN,
			"preview_text",
			"You are now an instance administrator",
		),
		Title: l.GetD(EMAILS_DOMAIN, "You are now an instance administrator"),
		Lead:  l.GetD(EMAILS_DOMAIN, "You can now manage every workspace, every user and the instance settings."),
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Open the administration panel"),
			Link: "/",
		},
		Help: helpInstanceAdmin(l),
	})
	return &mailing.Message{
		Template:   "instance_admin_granted",
		Recipient:  user.ID(),
		Workspace:  types.NullIDV7{},
		Subject:    l.GetD(EMAILS_DOMAIN, "You are now an instance administrator"),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}
