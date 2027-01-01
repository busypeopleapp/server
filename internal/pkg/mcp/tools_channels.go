package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
)

// ListChannelsInput takes nothing.
type ListChannelsInput struct {
	Archived bool `json:"archived,omitempty" jsonschema:"list archived conversations too"`
}

// ListChannelsOutput are the conversations of the user, private ones left
// out.
type ListChannelsOutput struct {
	Channels []Channel `json:"channels"`
}

// Channel is a conversation: a channel, a group, a direct conversation or
// a topic.
type Channel struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"                  jsonschema:"channel, group, direct or topic"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	State       string `json:"state"                 jsonschema:"open, closed (read-only) or archived"`
	Unread      int64  `json:"unread,omitempty"      jsonschema:"how many messages the user has not read"`
}

// ReadMessagesInput is a page of a conversation, newest last.
type ReadMessagesInput struct {
	Channel string `json:"channel"          jsonschema:"the conversation id"`
	Before  int64  `json:"before,omitempty" jsonschema:"only messages before this seq, for the previous page; the latest when 0"`
	Limit   int    `json:"limit,omitempty"  jsonschema:"how many messages to return, 20 by default, 100 at most"`
}

// ReadMessagesOutput are messages, oldest first.
type ReadMessagesOutput struct {
	Messages []Message `json:"messages"`
}

// SearchMessagesInput searches the conversations.
type SearchMessagesInput struct {
	Query   string `json:"query"             jsonschema:"words to find in the messages"`
	Channel string `json:"channel,omitempty" jsonschema:"only in this conversation"`
	Limit   int    `json:"limit,omitempty"   jsonschema:"how many messages to return, 20 by default, 100 at most"`
	Offset  int    `json:"offset,omitempty"  jsonschema:"how many messages to skip, for the next page"`
}

// SearchMessagesOutput are messages found, newest first.
type SearchMessagesOutput struct {
	Messages []Message `json:"messages"`
	More     bool      `json:"more"     jsonschema:"whether more messages match, on the next page"`
}

// PostMessageInput is a new message.
type PostMessageInput struct {
	Channel string `json:"channel"          jsonschema:"the conversation id"`
	Body    string `json:"body"             jsonschema:"the message, in Markdown"`
	Thread  string `json:"thread,omitempty" jsonschema:"the id of a message to reply to in its thread"`
}

// Message is a message of a conversation.
type Message struct {
	ID          string     `json:"id"`
	Channel     string     `json:"channel"`
	ChannelName string     `json:"channel_name,omitempty"`
	Seq         int64      `json:"seq"                    jsonschema:"its position in the conversation"`
	Author      *UserRef   `json:"author,omitempty"`
	Kind        string     `json:"kind"`
	Body        string     `json:"body,omitempty"`
	Thread      string     `json:"thread,omitempty"       jsonschema:"the message whose thread this is a reply in"`
	Replies     int32      `json:"replies,omitempty"      jsonschema:"how many replies its thread has"`
	CreatedAt   time.Time  `json:"created_at"`
	EditedAt    *time.Time `json:"edited_at,omitempty"`
	ViaApp      string     `json:"via_app,omitempty"      jsonschema:"the AI app the message was written with, through MCP, acting as its author; absent when written in BusyPeople"`
	Buttons     []Button   `json:"buttons,omitempty"      jsonschema:"the buttons under a message of an integration's bot"`
	Dimmed      bool       `json:"dimmed,omitempty"       jsonschema:"true for a message of an integration's bot shown greyed: it is no longer to be dealt with, its text says why"`
}

// registerChannelTools adds the tools on conversations.
func (h *Handler) registerChannelTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:  "list_channels",
		title: "List channels",
		description: "Lists the conversations the user is in (channels, groups, direct conversations, topics), " +
			"with their unread counts. End-to-end encrypted private conversations are never available here.",
	}, h.listChannels)
	addTool(h, full, read, toolSpec{
		name:  "read_messages",
		title: "Read messages",
		description: "Reads the latest messages of a conversation, or earlier ones, oldest first, with the buttons " +
			"of integrations' messages.",
	}, h.readMessages)
	addTool(h, full, read, toolSpec{
		name:        "search_messages",
		title:       "Search messages",
		description: "Searches the messages of the conversations the user can read, newest first.",
	}, h.searchMessages)
	addTool(h, full, read, toolSpec{
		name:  "post_message",
		title: "Post a message",
		description: "Posts a message as the user in a conversation they are in, or as a reply in a message's " +
			"thread. It cannot post in end-to-end encrypted private conversations.",
		write: true,
	}, h.postMessage)
	h.registerFormTools(full, read)
}

func (h *Handler) listChannels(
	ctx context.Context,
	c *Caller,
	in ListChannelsInput,
) (ListChannelsOutput, *oauth.Target, error) {
	if err := h.chats.RequireEnabled(ctx, c.Workspace.ID()); err != nil {
		return ListChannelsOutput{}, nil, chatError(err)
	}
	list, err := h.chats.ListMine(ctx, c.Workspace.ID(), c.User.ID(), chats.ListParams{WithArchived: in.Archived})
	if err != nil {
		return ListChannelsOutput{}, nil, chatError(err)
	}
	out := ListChannelsOutput{Channels: make([]Channel, 0, len(list))}
	for _, ch := range list {
		if ch.Visibility == repository.ChatVisibilityPrivate {
			continue
		}
		item := Channel{
			ID:          ch.ID.String(),
			Kind:        string(ch.Kind),
			Name:        ch.Name,
			Description: ch.Description,
			State:       string(ch.State),
		}
		if ch.Membership != nil {
			item.Unread = max(ch.LastSeq-ch.Membership.LastReadSeq, 0)
		}
		out.Channels = append(out.Channels, item)
	}
	return out, nil, nil
}

func (h *Handler) readMessages(
	ctx context.Context,
	c *Caller,
	in ReadMessagesInput,
) (ReadMessagesOutput, *oauth.Target, error) {
	ch, err := h.readableChat(ctx, c, in.Channel)
	if err != nil {
		return ReadMessagesOutput{}, nil, err
	}
	limit, _ := page(in.Limit, 0)
	params := chats.MessagesParams{Limit: limit}
	if in.Before > 0 {
		params.Before = &in.Before
	}
	list, err := h.chats.Messages(ctx, c.Workspace.ID(), ch.ID, chatActor(c), params)
	if err != nil {
		return ReadMessagesOutput{}, nil, chatError(err)
	}
	people := h.newPeople(ctx, c)
	out := ReadMessagesOutput{Messages: make([]Message, 0, len(list))}
	for _, m := range list {
		if m.DeletedAt == nil {
			out.Messages = append(out.Messages, messageOut(ctx, m, "", people))
		}
	}
	slices.SortFunc(out.Messages, func(a, b Message) int { return int(a.Seq - b.Seq) })
	return out, chatTarget(ch.Chat), nil
}

func (h *Handler) searchMessages(
	ctx context.Context,
	c *Caller,
	in SearchMessagesInput,
) (SearchMessagesOutput, *oauth.Target, error) {
	if err := h.chats.RequireEnabled(ctx, c.Workspace.ID()); err != nil {
		return SearchMessagesOutput{}, nil, chatError(err)
	}
	params := chats.SearchParams{Query: in.Query}
	params.Limit, params.Offset = page(in.Limit, in.Offset)
	var target *oauth.Target
	if in.Channel != "" {
		ch, err := h.readableChat(ctx, c, in.Channel)
		if err != nil {
			return SearchMessagesOutput{}, nil, err
		}
		params.Chat, target = new(ch.ID), chatTarget(ch.Chat)
	}
	results, more, err := h.chats.Search(ctx, c.Workspace.ID(), chatActor(c), params)
	if err != nil {
		return SearchMessagesOutput{}, nil, chatError(err)
	}
	people := h.newPeople(ctx, c)
	out := SearchMessagesOutput{Messages: make([]Message, 0, len(results)), More: more}
	for _, r := range results {
		if len(r.Ciphertext) == 0 && r.DeletedAt == nil {
			out.Messages = append(out.Messages, messageOut(ctx, r.Message, r.ChatName, people))
		}
	}
	return out, target, nil
}

func (h *Handler) postMessage(ctx context.Context, c *Caller, in PostMessageInput) (Message, *oauth.Target, error) {
	ch, err := h.readableChat(ctx, c, in.Channel)
	if err != nil {
		return Message{}, nil, err
	}
	if strings.TrimSpace(in.Body) == "" {
		return Message{}, nil, Invalid("the message is empty")
	}
	thread, err := parseOptionalID("thread", in.Thread)
	if err != nil {
		return Message{}, nil, err
	}
	m, err := h.chats.Send(ctx, c.Workspace.ID(), ch.ID, chats.SendParams{
		ID:         types.NewIDV7Random(),
		Body:       in.Body,
		ThreadRoot: thread,
		Actor:      chatActor(c),
	})
	if err != nil {
		return Message{}, nil, chatError(err)
	}
	return messageOut(ctx, m, ch.Name, h.newPeople(ctx, c)), &oauth.Target{
		Type: "message", ID: m.ID.String(), Label: ch.Name,
	}, nil
}

// readableChat finds a conversation the caller may read, refusing
// end-to-end encrypted private ones: the server cannot read them.
func (h *Handler) readableChat(ctx context.Context, c *Caller, raw string) (chats.ChatWithMember, error) {
	id, err := parseID("channel", raw)
	if err != nil {
		return chats.ChatWithMember{}, err
	}
	ch, err := h.chats.RequireReader(ctx, c.Workspace.ID(), id, chatActor(c))
	if err != nil {
		return chats.ChatWithMember{}, chatError(err)
	}
	if ch.Visibility == repository.ChatVisibilityPrivate {
		return chats.ChatWithMember{}, Denied("private conversations are end-to-end encrypted: apps cannot read " +
			"nor post in them")
	}
	return ch, nil
}

// chatActor is the caller, for the chat access rules.
func chatActor(c *Caller) chats.Actor {
	return chats.Actor{User: c.User.ID(), WorkspaceAdmin: c.Admin}
}

// messageOut writes a message.
func messageOut(ctx context.Context, m chats.Message, chatName string, people *people) Message {
	buttons, dimmed := payloadOut(ctx, m, people)
	return Message{
		ID:          m.ID.String(),
		Channel:     m.Chat.String(),
		ChannelName: chatName,
		Seq:         m.Seq,
		Author:      people.refPtr(ctx, m.Author),
		Kind:        string(m.Kind),
		Body:        m.Body,
		Thread:      ptrID(m.ThreadRoot),
		Replies:     m.ThreadRepliesCount,
		CreatedAt:   m.CreatedAt,
		EditedAt:    m.EditedAt,
		ViaApp:      appName(m.ViaApp),
		Buttons:     buttons,
		Dimmed:      dimmed,
	}
}

// chatTarget is a conversation, for the call history.
func chatTarget(ch chats.Chat) *oauth.Target {
	return &oauth.Target{Type: "channel", ID: ch.ID.String(), Label: ch.Name}
}

// chatError tells the app why a conversation call failed, or keeps an
// unexpected error to log.
func chatError(err error) error {
	switch {
	case errors.Is(err, chats.ErrDisabled):
		return Denied("conversations are turned off in this workspace")
	case errors.Is(err, chats.ErrNoSuchChat):
		return Invalid("no such conversation, or the user cannot read it")
	case errors.Is(err, chats.ErrNotMember):
		return Denied("the user is not in this conversation")
	case errors.Is(err, chats.ErrForbidden), errors.Is(err, chats.ErrBanned):
		return Denied("the user may not post in this conversation")
	case errors.Is(err, chats.ErrReadOnly):
		return Denied("this conversation is read-only")
	case errors.Is(err, chats.ErrEmptyMessage):
		return Invalid("the message is empty")
	case errors.Is(err, chats.ErrMessageTooLong):
		return Invalid("the message is too long")
	case errors.Is(err, chats.ErrInvalidThread):
		return Invalid("no such message to reply to in this conversation")
	case errors.Is(err, workhours.ErrOutsideWorkHours):
		return Denied("the workspace refuses this outside working hours")
	default:
		return fmt.Errorf("conversation call failed: %w", err)
	}
}
