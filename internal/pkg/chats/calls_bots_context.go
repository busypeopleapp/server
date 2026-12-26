package chats

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// BotCallKind is what the call of a bot belongs to.
type BotCallKind string

// The kinds.
const (
	BotCallInChannel BotCallKind = "channel"
	BotCallInTopic   BotCallKind = "topic"
	BotCallInEvent   BotCallKind = "event"
)

// BotCall is a call as a bot invited to it, or in it, reads it: what it is
// about and who is in it, whatever else the bot may read in the workspace.
type BotCall struct {
	// ID is the bot's presence in the call.
	ID        types.IDV7      `json:"id"`
	Call      types.IDV7      `json:"call"`
	StartedAt time.Time       `json:"started_at"`
	State     CallBotState    `json:"state"`
	InvitedBy *CallBotInviter `json:"invited_by,omitempty"`
	InvitedAt time.Time       `json:"invited_at"`
	ExpiresAt *time.Time      `json:"expires_at,omitempty"`
	JoinedAt  *time.Time      `json:"joined_at,omitempty"`
	// Kind tells which of Chat, Task and Event are set.
	Kind  BotCallKind   `json:"kind"`
	Chat  *BotCallChat  `json:"chat,omitempty"`
	Task  *BotCallTask  `json:"task,omitempty"`
	Event *BotCallEvent `json:"event,omitempty"`
	// Project is the one of the task of a topic, else the one named in the
	// invitation, while the bot sees it.
	Project      *BotCallProject `json:"project,omitempty"`
	Participants []BotCallPerson `json:"participants"`
}

// BotCallChat is the chat of a call.
type BotCallChat struct {
	ID          types.IDV7 `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
}

// BotCallTask is the task of a topic.
type BotCallTask struct {
	ID     types.IDV7 `json:"id"`
	Number int64      `json:"number"`
	Name   string     `json:"name"`
	// Description is in Markdown; left out of events.
	Description string           `json:"description,omitempty"`
	Status      string           `json:"status,omitempty"`
	Assignee    *BotCallAttendee `json:"assignee,omitempty"`
	DueDate     *time.Time       `json:"due_date,omitempty"`
	CompletedAt *time.Time       `json:"completed_at,omitempty"`
	URL         string           `json:"url"`
}

// BotCallProject is a project.
type BotCallProject struct {
	ID   types.IDV7 `json:"id"`
	Name string     `json:"name"`
}

// BotCallEvent is the calendar event of a call, or the occurrence of a
// series.
type BotCallEvent struct {
	ID          types.IDV7        `json:"id"`
	Occurrence  *time.Time        `json:"occurrence,omitempty"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	Location    string            `json:"location,omitempty"`
	Start       time.Time         `json:"start"`
	End         time.Time         `json:"end"`
	Attendees   []BotCallAttendee `json:"attendees"`
}

// BotCallAttendee is a member, by name.
type BotCallAttendee struct {
	User types.IDV7 `json:"user"`
	Name string     `json:"name"`
}

// BotCallPerson is someone who takes part in a call, or did.
type BotCallPerson struct {
	User types.IDV7 `json:"user"`
	Name string     `json:"name"`
	// External tells a guest, from outside the workspace.
	External bool `json:"external"`
	// Present tells they are in the call now.
	Present bool `json:"present"`
	// Answer is whether the bot gets their audio; nil before they answer,
	// and it does not get it then.
	Answer *repository.ChatCallBotAnswer `json:"answer"`
}

// BotRemoved tells a bot that it is no longer in a call, or invited to it.
type BotRemoved struct {
	Bot    types.IDV7                 `json:"id"`
	Call   types.IDV7                 `json:"call"`
	Reason repository.ChatCallBotLeft `json:"reason"`
}

// BotCallEnded tells a bot that its call ended.
type BotCallEnded struct {
	Bot      types.IDV7 `json:"id"`
	Call     types.IDV7 `json:"call"`
	Duration int64      `json:"duration_s"`
	Reason   string     `json:"reason"`
}

// CallsOfBot returns the calls a bot is invited to or in now, read on the
// primary.
func (i *Instance) CallsOfBot(ctx context.Context, workspace, user types.IDV7) ([]BotCall, error) {
	q := i.db.Write().GetRepository()
	rows, err := q.SelectPresentCallsOfBot(ctx, &repository.SelectPresentCallsOfBotParams{
		Workspace: workspace, UserID: user,
	})
	if err != nil {
		i.logger.Warn("failed to list the calls of a bot", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make([]BotCall, 0, len(rows))
	for _, r := range rows {
		c, readErr := i.CallOfBot(ctx, workspace, r.ID, user)
		if errors.Is(readErr, ErrBotGone) {
			continue
		}
		if readErr != nil {
			return nil, readErr
		}
		out = append(out, c)
	}
	return out, nil
}

// CallOfBot reads the call a bot is invited to or in, by its presence there,
// on the primary: [ErrBotGone] once it left or the call ended.
func (i *Instance) CallOfBot(ctx context.Context, workspace, id, user types.IDV7) (BotCall, error) {
	q := i.db.Write().GetRepository()
	bot, err := i.botOf(ctx, q, workspace, id)
	if err != nil {
		return BotCall{}, err
	}
	if bot.User != user {
		return BotCall{}, ErrNoSuchBot
	}
	row, err := q.SelectChatCall(ctx, &repository.SelectChatCallParams{Workspace: workspace, ID: bot.Call})
	if err != nil {
		i.logger.Warn("failed to read the call of a bot", zap.Error(err))
		return BotCall{}, db.Error(err)
	}
	if bot.LeftAt.Valid || row.EndedAt.Valid {
		return BotCall{}, ErrBotGone
	}
	calls, err := i.withParticipants(ctx, q, workspace, []*repository.ChatsCall{row})
	if err != nil {
		return BotCall{}, err
	}
	return i.botCall(ctx, q, calls[0], bot, true)
}

// botCall is a call as one of its bots reads it. With `full`, the task's
// description is there too: it may be long, for an event.
func (i *Instance) botCall(
	ctx context.Context,
	q repository.TXQuerier,
	call Call,
	bot *repository.ChatsCallsBot,
	full bool,
) (BotCall, error) {
	out := BotCall{
		ID: bot.ID, Call: call.ID, StartedAt: call.StartedAt, State: botState(bot), InvitedAt: bot.InvitedAt,
		JoinedAt: db.ToTimePTR(bot.JoinedAt), Kind: BotCallInEvent,
	}
	if out.State == CallBotInvited {
		out.ExpiresAt = &bot.ExpiresAt
	}
	if bot.InvitedBy.Valid {
		by := bot.InvitedBy.IDV7
		out.InvitedBy = &CallBotInviter{User: by, Name: i.memberNames(ctx, bot.Workspace, []types.IDV7{by})[by]}
	}
	var err error
	if out.Participants, err = i.botCallPeople(ctx, q, call, bot.ID); err != nil {
		return BotCall{}, err
	}
	if bot.Project.Valid {
		if out.Project, err = i.botCallProject(ctx, q, bot); err != nil {
			return BotCall{}, err
		}
	}
	if call.Chat.Zero() {
		if call.Event != nil {
			out.Event, err = i.botCallEvent(ctx, q, call)
		}
		return out, err
	}
	err = i.botCallChat(ctx, q, call, full, &out)
	return out, err
}

// botCallChat adds the chat of a call to what its bot reads, with the task
// of a topic and its project.
func (i *Instance) botCallChat(
	ctx context.Context,
	q repository.TXQuerier,
	call Call,
	full bool,
	out *BotCall,
) error {
	row, err := q.SelectChat(ctx, &repository.SelectChatParams{Workspace: call.Workspace, ID: call.Chat})
	if err != nil {
		i.logger.Warn("failed to read the chat of a call", zap.Error(err))
		return db.Error(err)
	}
	c := chatFromDB(&row.Chat)
	out.Kind = BotCallInChannel
	out.Chat = &BotCallChat{ID: c.ID, Name: c.Name, Description: c.Description}
	if c.Kind != repository.ChatKindTopic {
		return nil
	}
	out.Kind = BotCallInTopic
	if c.SubjectType != SubjectTask || c.SubjectID == nil {
		return nil
	}
	t, err := q.SelectTaskForCall(ctx, &repository.SelectTaskForCallParams{
		Workspace: call.Workspace, ID: *c.SubjectID,
	})
	if db.IsErrNotFound(err) {
		return nil
	}
	if err != nil {
		i.logger.Warn("failed to read the task of a call", zap.Error(err))
		return db.Error(err)
	}
	task := BotCallTask{
		ID: t.ID, Number: t.Number, Name: t.Name, Status: t.Status, DueDate: db.ToTimePTR(t.DueDate),
		CompletedAt: db.ToTimePTR(t.CompletedAt),
	}
	if t.Assignee.Valid {
		task.Assignee = &BotCallAttendee{
			User: t.Assignee.IDV7,
			Name: i.memberNames(ctx, call.Workspace, []types.IDV7{t.Assignee.IDV7})[t.Assignee.IDV7],
		}
	}
	if task.URL, err = i.workspaces.BuildLink(ctx, types.NewNullIDV7FromIDV7(&call.Workspace),
		fmt.Sprintf("/tasks/%d", t.Number)); err != nil {
		return fmt.Errorf("failed to build the link to a task: %w", err)
	}
	if full && t.DescriptionDocument.Valid {
		if task.Description, err = i.markdownOf(ctx, call.Workspace, t.DescriptionDocument.IDV7); err != nil {
			return err
		}
	}
	out.Task, out.Project = &task, &BotCallProject{ID: t.Project, Name: t.ProjectName}
	return nil
}

// markdownOf is the content of a document in Markdown.
func (i *Instance) markdownOf(ctx context.Context, workspace, document types.IDV7) (string, error) {
	content, err := i.documents.LatestContent(ctx, document)
	if err != nil {
		return "", fmt.Errorf("failed to read a task's description: %w", err)
	}
	links, err := i.documents.MarkdownLinks(ctx, workspace)
	if err != nil {
		return "", fmt.Errorf("failed to read the links of a task's description: %w", err)
	}
	return documents.ProseMirrorMarkdown(content, links), nil
}

// botCallProject is the project a bot was invited about; nil when it does
// not see it any more.
func (i *Instance) botCallProject(
	ctx context.Context,
	q repository.TXQuerier,
	bot *repository.ChatsCallsBot,
) (*BotCallProject, error) {
	p, err := q.SelectProjectForCall(ctx, &repository.SelectProjectForCallParams{
		Project: bot.Project.IDV7, Workspace: bot.Workspace, Bot: bot.User,
	})
	if db.IsErrNotFound(err) {
		return nil, nil //nolint:nilnil // the bot does not see it
	}
	if err != nil {
		i.logger.Warn("failed to read the project of a call", zap.Error(err))
		return nil, db.Error(err)
	}
	return &BotCallProject{ID: p.ID, Name: p.Name}, nil
}

// botCallEvent is the event of a call, with who is invited to it, bots left
// out; nil once it is gone.
func (i *Instance) botCallEvent(ctx context.Context, q repository.TXQuerier, call Call) (*BotCallEvent, error) {
	e, err := q.SelectEventForCall(ctx, &repository.SelectEventForCallParams{
		Occurrence: db.FromTimePTR(call.Occurrence), Workspace: call.Workspace, Event: *call.Event,
	})
	if db.IsErrNotFound(err) {
		return nil, nil //nolint:nilnil // deleted meanwhile
	}
	if err != nil {
		i.logger.Warn("failed to read the event of a call", zap.Error(err))
		return nil, db.Error(err)
	}
	rows, err := q.SelectEventAttendees(ctx, &repository.SelectEventAttendeesParams{
		Workspace: call.Workspace, Events: []types.IDV7{e.ID},
	})
	if err != nil {
		i.logger.Warn("failed to list the attendees of a call's event", zap.Error(err))
		return nil, db.Error(err)
	}
	var people []types.IDV7
	if e.CreatedBy.Valid {
		people = append(people, e.CreatedBy.IDV7)
	}
	for _, r := range rows {
		if !r.Occurrence.Valid && !slices.Contains(people, r.User) {
			people = append(people, r.User)
		}
	}
	out := &BotCallEvent{
		ID: e.ID, Occurrence: call.Occurrence, Title: e.Title, Description: e.Description, Location: e.Location,
		Start: e.StartsAt, End: e.EndsAt, Attendees: []BotCallAttendee{},
	}
	names := i.memberNames(ctx, call.Workspace, people)
	for _, u := range people {
		if name, ok := names[u]; ok {
			out.Attendees = append(out.Attendees, BotCallAttendee{User: u, Name: name})
		}
	}
	return out, nil
}

// botCallPeople are the people who take part in a call, or did, with their
// answers to a bot.
func (i *Instance) botCallPeople(
	ctx context.Context,
	q repository.TXQuerier,
	call Call,
	bot types.IDV7,
) ([]BotCallPerson, error) {
	answers, err := i.answersTo(ctx, q, call.Workspace, []types.IDV7{bot})
	if err != nil {
		return nil, err
	}
	var members []types.IDV7
	for _, p := range call.Participants {
		if !p.External {
			members = append(members, p.User)
		}
	}
	names := i.memberNames(ctx, call.Workspace, members)
	out := []BotCallPerson{}
	for _, p := range call.Participants {
		at := slices.IndexFunc(out, func(o BotCallPerson) bool { return o.User == p.User && o.External == p.External })
		if at < 0 {
			at = len(out)
			person := BotCallPerson{User: p.User, Name: p.Name, External: p.External}
			if !p.External {
				person.Name = names[p.User]
			}
			if a := answers[bot][callPerson{p.User, p.External}]; a != nil {
				person.Answer = &a.Answer
			}
			out = append(out, person)
		}
		out[at].Present = out[at].Present || p.LeftAt == nil
	}
	return out, nil
}

// memberNames are the display names of people of a workspace, by id: bots
// and those who are gone are left out.
func (i *Instance) memberNames(ctx context.Context, workspace types.IDV7, ids []types.IDV7) map[types.IDV7]string {
	out := map[types.IDV7]string{}
	if len(ids) == 0 {
		return out
	}
	nicknames, err := i.workspaceSettings.Bool(ctx, workspace, workspacesettings.UseNicknames)
	if err != nil {
		i.logger.Warn("failed to read whether the workspace uses nicknames", zap.Error(err))
		nicknames = true
	}
	for _, id := range ids {
		if _, known := out[id]; known {
			continue
		}
		u, readErr := i.users.Get(ctx, id)
		if errors.Is(readErr, users.ErrNoSuchUser) || readErr == nil && u.Bot() {
			continue
		}
		if readErr != nil {
			i.logger.Warn("failed to read a member", zap.Error(readErr))
			continue
		}
		names, readErr := u.GetNames(ctx, types.NewNullIDV7FromIDV7(&workspace))
		if readErr != nil {
			i.logger.Warn("failed to read a member's names", zap.Error(readErr))
			continue
		}
		out[id] = names.DisplayName("", nicknames)
	}
	return out
}
