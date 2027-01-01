package integration

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// NewMessage is a message to post in a chat.
type NewMessage struct {
	// ID is the message's id, a UUIDv7 made less than 5 minutes ago:
	// posting the same id again answers the message stored, so a retry
	// never posts twice. [Client.PostMessage] makes one when empty.
	ID string `json:"id"`
	// Body is the text, in light Markdown; mentions are <@user id>.
	Body string `json:"body"`
	// ThreadRoot makes the message a reply in this message's thread.
	ThreadRoot string `json:"thread_root,omitempty"`
	// ReplyTo quotes this message of the chat.
	ReplyTo string `json:"reply_to,omitempty"`
	// Actions are the buttons under the message, [MaxActions] at most. A
	// server too old for them posts the message without: its answer then
	// has none ([Message.Actions]).
	Actions []Action `json:"actions,omitempty"`
	// Files are the ids of the files shown under the text, in their order,
	// uploaded by the bot for this chat ([Client.UploadFile]) and in no
	// other message: then Body may be empty. The error matches
	// [ErrInvalidFile] for another file, and [ErrTooManyFiles].
	Files []string `json:"files,omitempty"`
	// Dimmed shows the message greyed, as [MessageEdit.Dimmed] does.
	Dimmed bool `json:"dimmed,omitempty"`
}

// MessageEdit is what [Client.EditMessage] changes.
type MessageEdit struct {
	// Body is the new text; empty keeps it. A message needs a text or files.
	Body string `json:"body,omitempty"`
	// Actions replace the message's: nil keeps them, an empty slice
	// removes them. One with Once that was used stays used when given again
	// with its key; another key makes it work again.
	Actions []Action `json:"actions,omitzero"`
	// Files replace the message's, in this order: nil keeps them, an empty
	// slice removes them. They are ids of files the message has already, or
	// that a [NewMessage] could have. One removed is no longer shown to the
	// members but still exists, and may come back in this message: delete it
	// with [Client.DeleteFile] when it is no use.
	Files []string `json:"files,omitzero"`
	// Dimmed shows the message greyed (true), once it is no longer to be
	// dealt with, or as usual again (false); nil keeps it as it is. It is
	// only how the message looks: say why in its text, such as who did it.
	// Its buttons keep working. A server too old for it ignores it
	// ([Message.Dimmed] tells), but refuses an edit of nothing else.
	Dimmed *bool `json:"dimmed,omitempty"`
}

// MembersQuery filters and pages [Client.ListMembers].
type MembersQuery struct {
	// Text finds members by name, nickname or (for bots) handle; at least
	// 3 characters.
	Text string
	// Kind is person or bot; both when empty.
	Kind string
	// Offset and Limit page the list: the first Limit members from
	// Offset; the server's default page when Limit is 0.
	Offset, Limit int
}

// Ticket opens the realtime WebSocket, once, before it expires.
type Ticket struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expires_at"`
}

// PostMessage posts a message in a chat the bot is in (chats:write). When it
// is refused, its files stay as they were: another message may have them.
func (c *Client) PostMessage(ctx context.Context, chat string, m NewMessage) (*Message, error) {
	if m.ID == "" {
		m.ID = NewID()
	}
	out := &Message{}
	path := "/chats/" + url.PathEscape(chat) + "/messages"
	if err := c.doWithIcons(ctx, http.MethodPost, path, m, func() any {
		m.Actions = withoutFormIcons(m.Actions)
		return m
	}, out); err != nil {
		return nil, err
	}
	return out, nil
}

// EditMessage changes a message of the bot: its text, its actions, its files,
// whether it is dimmed, or several of them at once (chats:write). The members
// see it at once.
//
// A server too old to change the files of a message ignores them: the error is
// then [ErrFilesNotChanged], once the rest of the edit is made. It refuses an
// edit of the files alone.
func (c *Client) EditMessage(ctx context.Context, chat, message string, m MessageEdit) (*Message, error) {
	out := &Message{}
	path := "/chats/" + url.PathEscape(chat) + "/messages/" + url.PathEscape(message)
	if err := c.doWithIcons(ctx, http.MethodPatch, path, m, func() any {
		m.Actions = withoutFormIcons(m.Actions)
		return m
	}, out); err != nil {
		return nil, err
	}
	// The answer of an edit always has the files, even none.
	if m.Files != nil && out.Files == nil {
		return nil, ErrFilesNotChanged
	}
	return out, nil
}

// OpenDirectChat opens the bot's direct chat with a member, creating it
// the first time (chats:write): post in it with [Client.PostMessage].
func (c *Client) OpenDirectChat(ctx context.Context, user string) (*Chat, error) {
	in := struct {
		User string `json:"user"`
	}{user}
	out := &Chat{}
	if err := c.Do(ctx, http.MethodPost, "/chats/direct", in, out); err != nil {
		return nil, err
	}
	return out, nil
}

// OpenTopic opens the topic of a task, its chat, creating it the first time,
// and makes the bot a member (chats:write and tasks:read): post in it with
// [Client.PostMessage], with buttons if needed. It is [ErrNotFound] for a
// task the bot does not see. The topic of a task that is completed or
// archived is read-only ([Chat.State]).
func (c *Client) OpenTopic(ctx context.Context, task string) (*Chat, error) {
	in := struct {
		Task string `json:"task"`
	}{task}
	out := &Chat{}
	if err := c.Do(ctx, http.MethodPost, "/chats/topics", in, out); err != nil {
		return nil, err
	}
	return out, nil
}

// CommentTask comments on a task (tasks:write): a reply in a thread, or
// a new thread when thread is empty. text is plain text with <@user id>
// mentions ([CommentDoc]); [Client.CreateTaskComment] takes images too.
func (c *Client) CommentTask(ctx context.Context, project, task, thread, text string) (*Comment, error) {
	return c.CreateTaskComment(ctx, project, task, thread, CommentBody{Text: text})
}

// CommentPage comments on a page (pages:write): a reply in a thread, or
// a new thread on the whole page when thread is empty. text is plain
// text with <@user id> mentions ([CommentDoc]); [Client.CreatePageComment]
// takes images too.
func (c *Client) CommentPage(ctx context.Context, page, thread, text string) (*Comment, error) {
	return c.CreatePageComment(ctx, page, thread, CommentBody{Text: text})
}

// GetTask reads a task of a project (tasks:read).
func (c *Client) GetTask(ctx context.Context, project, task string) (*Task, error) {
	out := &Task{}
	if err := c.Do(ctx, http.MethodGet, taskPath(project, task), nil, out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetMember reads a member of the workspace, a person or a bot, removed
// ones included. No scope is needed.
func (c *Client) GetMember(ctx context.Context, user string) (*Member, error) {
	out := &Member{}
	if err := c.Do(ctx, http.MethodGet, "/workspaces/members/"+url.PathEscape(user), nil, out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetMembers reads up to 50 members at once, removed ones included. No
// scope is needed.
func (c *Client) GetMembers(ctx context.Context, users ...string) ([]Member, error) {
	if len(users) == 0 {
		return nil, nil
	}
	q := url.Values{"user_id": users}
	var out struct {
		List []Member `json:"list"`
	}
	if err := c.Do(ctx, http.MethodGet, "/workspaces/members_batch?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return out.List, nil
}

// ListMembers lists the workspace's members. No scope is needed.
func (c *Client) ListMembers(ctx context.Context, query MembersQuery) ([]Member, error) {
	q := url.Values{}
	if query.Text != "" {
		q.Set("text", query.Text)
	}
	if query.Kind != "" {
		q.Set("kind", query.Kind)
	}
	path := "/workspaces/members"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return readList[Member](ctx, c, path, itemsRange(query.Offset, query.Limit))
}

// Me reads the installation's bot, as a member.
func (c *Client) Me(ctx context.Context) (*Member, error) {
	return c.GetMember(ctx, c.in.BotID)
}

// RealtimeTicket gets a ticket to open the realtime WebSocket: single
// use, valid 30 s. [Bot.Stream] gets its own.
func (c *Client) RealtimeTicket(ctx context.Context) (*Ticket, error) {
	out := &Ticket{}
	if err := c.Do(ctx, http.MethodPost, "/realtime/tickets", nil, out); err != nil {
		return nil, err
	}
	return out, nil
}
