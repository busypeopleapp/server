package integration

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
)

// Where a bot is mentioned.
const (
	// WhereMessage is a chat message.
	WhereMessage = "message"
	// WhereTaskComment is a comment on a task.
	WhereTaskComment = "task_comment"
	// WherePageComment is a comment on a page.
	WherePageComment = "page_comment"
)

// errUnknownPlace is a mention the SDK cannot answer.
var errUnknownPlace = errors.New("cannot answer a mention there")

// Mention is a bot.mentioned event: someone asks the bot something by
// mentioning it, in a message, a task comment or a page comment.
type Mention struct {
	*Event

	// Where is [WhereMessage], [WhereTaskComment] or [WherePageComment].
	Where string
	// Text is the content in Markdown, member mentions written
	// <@user id>; [Mention.Request] leaves the bot's own out.
	Text string
	// Mentions are the members it mentions, the bot among them.
	Mentions []string
	// Author is who wrote it, read through the API: its UserID is empty
	// when their account is gone, and only the UserID is set when it
	// could not be read.
	Author Member
	// Chat, ThreadRoot (the thread to answer in) and Message, for a
	// message.
	Chat       string
	ThreadRoot string
	Message    *Message
	// Project and Task, for a comment on a task.
	Project string
	Task    *Task
	// Page, for a comment on a page.
	Page *Page
	// Thread (to reply in) and Comment, for a comment.
	Thread  string
	Comment string
}

// Request is the text without the bot's own mentions: what is asked.
func (m *Mention) Request() string {
	if m.client == nil || m.client.in.BotID == "" {
		return strings.TrimSpace(m.Text)
	}
	own := regexp.MustCompile(`[ \t]*<@(?i:` + regexp.QuoteMeta(m.client.in.BotID) + `)>[ \t]*`)
	return strings.TrimSpace(own.ReplaceAllString(m.Text, " "))
}

// Reply answers where the bot was asked: in the message's thread, or in
// the comment's thread. text is Markdown for a message; for a comment,
// plain text with <@user id> mentions ([CommentDoc]).
func (m *Mention) Reply(ctx context.Context, text string) error {
	c := m.Client()
	var err error
	switch {
	case m.Where == WhereMessage && m.Chat != "":
		_, err = c.PostMessage(ctx, m.Chat, NewMessage{Body: text, ThreadRoot: m.ThreadRoot})
	case m.Where == WhereTaskComment && m.Task != nil:
		project := m.Project
		if project == "" {
			project = m.Task.Project
		}
		_, err = c.CommentTask(ctx, project, m.Task.ID, m.Thread, text)
	case m.Where == WherePageComment && m.Page != nil:
		_, err = c.CommentPage(ctx, m.Page.ID, m.Thread, text)
	default:
		return fmt.Errorf("%w: %q", errUnknownPlace, m.Where)
	}
	return err
}

// mentionObject is the object of bot.mentioned.
type mentionObject struct {
	Where      string   `json:"where"`
	Text       string   `json:"text"`
	Mentions   []string `json:"mentions"`
	Author     *string  `json:"author"`
	Chat       string   `json:"chat"`
	ThreadRoot string   `json:"thread_root"`
	Message    *Message `json:"message"`
	Project    string   `json:"project"`
	Task       *Task    `json:"task"`
	Page       *Page    `json:"page"`
	Thread     string   `json:"thread"`
	Comment    string   `json:"comment"`
}

// decodeMention reads a bot.mentioned event, and its author through the
// API.
func decodeMention(e *Event) (*Mention, error) {
	var o mentionObject
	if err := e.Decode(&o); err != nil {
		return nil, err
	}
	m := &Mention{
		Event: e, Where: o.Where, Text: o.Text, Mentions: o.Mentions,
		Chat: o.Chat, ThreadRoot: o.ThreadRoot, Message: o.Message,
		Project: o.Project, Task: o.Task, Page: o.Page, Thread: o.Thread, Comment: o.Comment,
	}
	if o.Author != nil && *o.Author != "" {
		m.Author = Member{UserID: *o.Author}
	}
	return m, nil
}

// resolveAuthor reads the mention's author through the API; a failure is
// logged, the author keeping only its id.
func (m *Mention) resolveAuthor(ctx context.Context, logger *slog.Logger) {
	if m.Author.UserID == "" || m.client == nil {
		return
	}
	author, err := m.client.GetMember(ctx, m.Author.UserID)
	if err != nil {
		logger.WarnContext(ctx, "failed to read a mention's author",
			slog.String("event", m.ID), slog.String("author", m.Author.UserID), slog.Any("error", err))
		return
	}
	m.Author = *author
}
