package mails

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// NotificationsDigest is the email telling a member about their unread
// notifications in a workspace: the latest as rows, and how many there
// are. A daily digest stays valid longer.
func NotificationsDigest(
	_ context.Context,
	user users.User,
	workspace workspaces.Workspace,
	items []mailing.MessageItem,
	total int,
	daily bool,
) (*mailing.Message, error) {
	l := user.Locale()

	preview := l.GetDC(EMAILS_DOMAIN, "preview_text", "Notifications are waiting for you")
	if len(items) > 0 {
		preview = items[0].Text
	}
	var more string
	if n := total - len(items); n > 0 && len(items) > 0 {
		// @gettext:%d is the number of other notifications
		more = l.GetDN(EMAILS_DOMAIN, "+%d more notification", "+%d more notifications", n, n)
	}
	footer := l.GetD(
		EMAILS_DOMAIN,
		"You can choose to get these emails once a day at the time you pick, a few times a day, or never.",
	)

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: preview,
		Workspace:   header(workspace),
		// @gettext:%d is the number of unread notifications
		Title: l.GetDN(EMAILS_DOMAIN, "%d unread notification", "%d unread notifications", total, total),
		Items: items,
		More:  more,
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Open my notifications"),
			Link: "/notifications",
		},
		FooterNote: footer,
		ContactPreferences: mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Manage my notification emails"),
			Link: emailPreferencesPath,
		},
		Help: helpNotifications(l),
	})

	// @gettext:%s is the workspace name
	subject := l.GetD(EMAILS_DOMAIN, "Unread notifications in %s", workspace.Name())
	expiration := 24 * time.Hour
	if daily {
		// @gettext:%s is the workspace name
		subject = l.GetD(EMAILS_DOMAIN, "Your daily notifications for %s", workspace.Name())
		expiration = 48 * time.Hour
	}
	return &mailing.Message{
		Template:   "notifications_digest",
		Recipient:  user.ID(),
		Workspace:  workspace.NullID(),
		Subject:    subject,
		Data:       &data,
		Expiration: time.Now().Add(expiration),
	}, nil
}
