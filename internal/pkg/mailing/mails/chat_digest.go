package mails

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// ChatDigestItem is an unread message listed in a chat digest.
type ChatDigestItem struct {
	// ChatKind is `direct`, `group`, `channel` or `topic`.
	ChatKind string
	// ChatName is the chat's name, empty for direct chats and unnamed
	// groups.
	ChatName string
	// Author is the sender's display name.
	Author string
	// Excerpt is the beginning of the message.
	Excerpt string
	// At is when it was sent, ready to read (see [ItemTime]).
	At string
}

// ChatDigest returns the mail telling a user about chat messages they did
// not read: mentions, direct and group messages, followed threads. `total`
// counts them all when only the latest are listed; `daily` tells the daily
// digest from the batched notification.
func ChatDigest(
	_ context.Context,
	user users.User,
	workspace workspaces.Workspace,
	items []ChatDigestItem,
	total int,
	daily bool,
) (*mailing.Message, error) {
	l := user.Locale()

	rows := make([]mailing.MessageItem, 0, len(items))
	for _, item := range items {
		rows = append(rows, mailing.MessageItem{
			Kind: mailing.ItemMessage, Text: item.Author, Subject: item.Author,
			Place: chatPlace(l, item), Excerpt: item.Excerpt, At: item.At,
		})
	}
	preview := l.GetDC(EMAILS_DOMAIN, "preview_text", "Unread messages are waiting for you")
	if len(items) > 0 {
		// @gettext:%s are the sender and the message excerpt
		preview = l.GetD(EMAILS_DOMAIN, "%s: %s", items[0].Author, items[0].Excerpt)
	}
	var more string
	if n := total - len(items); n > 0 {
		// @gettext:%d is the number of other unread messages
		more = l.GetDN(EMAILS_DOMAIN, "+%d more message", "+%d more messages", n, n)
	}

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: preview,
		Workspace:   header(workspace),
		// @gettext:%d is the number of unread messages
		Title: l.GetDN(EMAILS_DOMAIN, "%d unread message", "%d unread messages", total, total),
		Items: rows,
		More:  more,
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Open the chats"),
			Link: "/chats",
		},
		FooterNote: l.GetD(EMAILS_DOMAIN, "You can choose to get these emails as they come, once a day, or never."),
		ContactPreferences: mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Manage my chat notifications"),
			Link: emailPreferencesPath,
		},
		Help: helpChatNotifications(l),
	})

	// @gettext:%s is the workspace name
	subject := l.GetD(EMAILS_DOMAIN, "Unread messages in %s", workspace.Name())
	expiration := 24 * time.Hour
	if daily {
		// @gettext:%s is the workspace name
		subject = l.GetD(EMAILS_DOMAIN, "Your daily chat digest for %s", workspace.Name())
		expiration = 48 * time.Hour
	}
	return &mailing.Message{
		Template:   "chat_digest",
		Recipient:  user.ID(),
		Workspace:  workspace.NullID(),
		Subject:    subject,
		Data:       &data,
		Expiration: time.Now().Add(expiration),
	}, nil
}

// chatPlace names the chat of a digest item: "#general", a group's or a
// topic's name, "Direct message".
func chatPlace(l i18n.Locale, item ChatDigestItem) string {
	switch {
	case item.ChatKind == "channel":
		return "#" + item.ChatName
	case item.ChatKind == "direct":
		return l.GetD(EMAILS_DOMAIN, "Direct message")
	case item.ChatName != "":
		return item.ChatName
	default:
		return l.GetD(EMAILS_DOMAIN, "Group")
	}
}
