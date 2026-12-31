package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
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
}

// MessageEdit is what [Client.EditMessage] changes.
type MessageEdit struct {
	// Body is the new text; empty keeps it.
	Body string `json:"body,omitempty"`
	// Actions replace the message's: nil keeps them, an empty slice
	// removes them. One with Once that was used stays used when given again
	// with its key; another key makes it work again.
	Actions []Action `json:"actions,omitzero"`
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

// PostMessage posts a message in a chat the bot is in (chats:write).
func (c *Client) PostMessage(ctx context.Context, chat string, m NewMessage) (*Message, error) {
	if m.ID == "" {
		m.ID = NewID()
	}
	out := &Message{}
	if err := c.Do(ctx, http.MethodPost, "/chats/"+url.PathEscape(chat)+"/messages", m, out); err != nil {
		return nil, err
	}
	return out, nil
}

// EditMessage changes a message of the bot, its text, its actions or both
// (chats:write).
func (c *Client) EditMessage(ctx context.Context, chat, message string, m MessageEdit) (*Message, error) {
	out := &Message{}
	path := "/chats/" + url.PathEscape(chat) + "/messages/" + url.PathEscape(message)
	if err := c.Do(ctx, http.MethodPatch, path, m, out); err != nil {
		return nil, err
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
// mentions ([CommentDoc]).
func (c *Client) CommentTask(ctx context.Context, project, task, thread, text string) (*Comment, error) {
	base := "/projects/" + url.PathEscape(project) + "/tasks/" + url.PathEscape(task) + "/threads"
	return c.comment(ctx, base, thread, text)
}

// CommentPage comments on a page (pages:write): a reply in a thread, or
// a new thread on the whole page when thread is empty. text is plain
// text with <@user id> mentions ([CommentDoc]).
func (c *Client) CommentPage(ctx context.Context, page, thread, text string) (*Comment, error) {
	return c.comment(ctx, "/documents/"+url.PathEscape(page)+"/threads", thread, text)
}

// GetTask reads a task of a project (tasks:read).
func (c *Client) GetTask(ctx context.Context, project, task string) (*Task, error) {
	out := &Task{}
	path := "/projects/" + url.PathEscape(project) + "/tasks/" + url.PathEscape(task)
	if err := c.Do(ctx, http.MethodGet, path, nil, out); err != nil {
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
	var header http.Header
	if query.Limit > 0 {
		header = http.Header{"Range": {"items=" + strconv.Itoa(query.Offset) + "-" +
			strconv.Itoa(query.Offset+query.Limit-1)}}
	}
	var out struct {
		List []Member `json:"list"`
	}
	if err := c.do(ctx, http.MethodGet, path, header, nil, &out); err != nil {
		return nil, err
	}
	return out.List, nil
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

// comment posts a comment: in thread, or as a new thread under base.
func (c *Client) comment(ctx context.Context, base, thread, text string) (*Comment, error) {
	body := struct {
		Content json.RawMessage `json:"content"`
	}{Content: CommentDoc(text)}
	if thread != "" {
		out := &Comment{}
		if err := c.Do(ctx, http.MethodPost, base+"/"+url.PathEscape(thread)+"/comments", body, out); err != nil {
			return nil, err
		}
		return out, nil
	}
	out := &Thread{}
	if err := c.Do(ctx, http.MethodPost, base, body, out); err != nil {
		return nil, err
	}
	if len(out.Comments) == 0 {
		return &Comment{}, nil
	}
	return &out.Comments[0], nil
}
