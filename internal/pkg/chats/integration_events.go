package chats

import (
	"context"
	"slices"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/pkg/types"
)

// integrationChange tells the workspace's integrations about a change of
// a chat's log (see [integrationevents]): a message created, edited or
// deleted, members added or removed. Encrypted messages tell them
// nothing; integrations leave private chats out anyway.
func (o *op) integrationChange(ctx context.Context, workspace, chat types.IDV7, eventType string, data any) error {
	c := integrationevents.Change{Workspace: workspace, Scope: &chat, Object: chat}
	switch eventType {
	case EventMessageCreated, EventMessageUpdated, EventMessageDeleted:
		msg, ok := data.(Message)
		if p, isPtr := data.(*Message); isPtr && p != nil {
			msg, ok = *p, true
		}
		if !ok || msg.Ciphertext != nil {
			return nil
		}
		c.Object, c.Data = msg.ID, msg
		switch eventType {
		case EventMessageCreated:
			c.Type, c.Actor = integrationevents.MessageCreated, msg.Author
		case EventMessageUpdated:
			c.Type = integrationevents.MessageUpdated
		default:
			c.Type, c.Actor = integrationevents.MessageDeleted, msg.DeletedBy
		}
	case EventMemberJoined, EventMemberLeft:
		d, ok := data.(memberEventData)
		if !ok || len(d.Users) == 0 {
			return nil
		}
		c.Type, c.Users, c.Actor = integrationevents.ChatMemberAdded, d.Users, d.By
		if eventType == EventMemberLeft {
			c.Type = integrationevents.ChatMemberRemoved
		}
	default:
		return nil
	}
	return o.i.integrations.Publish(ctx, o.tx, c)
}

// asked is who a new message asks: the members it mentions and, in a
// direct chat with an integration's bot (the only unencrypted direct
// chats), the bot, mentioned or not.
func asked(c *Chat, author types.IDV7, mentioned []types.IDV7) []types.IDV7 {
	if c.Kind != repository.ChatKindDirect || c.Visibility == repository.ChatVisibilityPrivate {
		return mentioned
	}
	other := otherOf(c, author)
	if other == nil || slices.Contains(mentioned, *other) {
		return mentioned
	}
	return append(slices.Clone(mentioned), *other)
}

// mentionChange tells the workspace's integrations about the members a
// message newly mentions (see [integrationevents]): those whose bot is
// among them hear about it ([integrationevents.BotMentioned]). Only the
// members of the chat are ever mentioned (the others stay plain text),
// @channel and @here are not mentions of anyone, and its author is left
// out. Nothing for an encrypted message: the server cannot read it.
func (o *op) mentionChange(ctx context.Context, workspace types.IDV7, msg Message, users []types.IDV7) error {
	if msg.Ciphertext != nil {
		return nil
	}
	users = slices.DeleteFunc(slices.Clone(users), func(u types.IDV7) bool {
		return msg.Author != nil && u == *msg.Author
	})
	if len(users) == 0 {
		return nil
	}
	root := msg.ThreadRoot
	if root == nil {
		root = &msg.ID
	}
	return o.i.integrations.Publish(ctx, o.tx, integrationevents.Change{
		Workspace: workspace,
		Type:      integrationevents.BotMentioned,
		Actor:     msg.Author,
		Scope:     &msg.Chat,
		Object:    msg.ID,
		Users:     users,
		Data: integrationevents.Mention{
			Where:      integrationevents.MentionInMessage,
			Text:       msg.Body,
			Mentions:   nonNil(msg.Mentions),
			Author:     msg.Author,
			ThreadRoot: root,
			Message:    msg,
		},
	})
}
