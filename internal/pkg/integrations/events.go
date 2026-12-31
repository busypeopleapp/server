package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/pkg/types"
)

// EventRetention is how long events are kept: deliveries end within a day
// (but a paused webhook's), and the WebSocket catches up within it.
const EventRetention = 7 * 24 * time.Hour

// handlerSource is the broker handler turning changes into events.
const handlerSource = "integrations_events"

// detailAssignee is the activity detail of an assignee change.
const detailAssignee = "assignee"

// HandleSource turns a change of a workspace (an IntegrationSource
// message, see integrationevents) into an event for each integration
// that asked for it, holds the read scope it needs and whose bot sees
// what changed, with a webhook delivery when it has a webhook. Nothing
// while integrations are off in the workspace, nothing for the changes
// an integration's bot made itself, and no bot.mentioned when a bot wrote
// the mention.
func (i *Instance) HandleSource(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.IntegrationSource](env)
	if err != nil {
		return err
	}
	ev := Event(msg.Event)
	if !ev.Known() {
		return nil
	}
	q := i.db.Write().GetRepository().WithTx(tx)
	rows, err := q.SelectListeningIntegrations(ctx, msg.WorkspaceID)
	if err != nil {
		return db.Error(err)
	}
	list, err := fromRows(rows)
	if err != nil {
		return err
	}
	if list = listeners(list, ev, msg); len(list) == 0 {
		return nil
	}
	if err = i.Availability(ctx, msg.WorkspaceID); err != nil {
		if errors.Is(err, ErrUnavailable) {
			return nil
		}
		return err
	}
	s := &source{msg: msg, envelope: env.ID, event: ev, tx: tx}
	if s.actor, err = i.actorOf(ctx, q, msg.ActorID); err != nil {
		return err
	}
	if ev == EventBotMentioned && s.actor != nil && s.actor.Kind == ActorBot {
		// A bot never asks another: one integration could drive another
		// with its scopes, and two could answer each other forever.
		return nil
	}
	for _, in := range list {
		if s.actor != nil && s.actor.ID == in.Bot {
			continue
		}
		if err = i.deliverSource(ctx, tx, q, in, s); err != nil {
			return err
		}
	}
	return nil
}

// addressed tells whether an event is for the bots it names only: those
// mentioned, in a call, or whose message's action or form was used.
func (e Event) addressed() bool {
	switch e { //nolint:exhaustive // every other event is for whoever asked for it
	case EventBotMentioned, EventMessageAction, EventFormOpened, EventFormSubmitted, EventCallInvited,
		EventCallConsentChanged, EventCallBotRemoved, EventCallEnded:
		return true
	default:
		return false
	}
}

// listeners keeps the integrations that asked for an event: for
// bot.mentioned, message.action and the events of forms and calls, only
// those of the bots named.
func listeners(list []Integration, ev Event, msg *messages.IntegrationSource) []Integration {
	return slices.DeleteFunc(list, func(in Integration) bool {
		if ev.addressed() {
			return !in.wants(ev) || !slices.Contains(msg.Users, in.Bot)
		}
		return !in.wants(ev) && (!ev.isTask() || !in.wants(EventTaskAssigned))
	})
}

// source is a change being turned into events, with what was read of it
// once for every integration.
type source struct {
	msg      *messages.IntegrationSource
	envelope types.IDV7
	// tx is the handler's transaction: every read of what changed and
	// who sees it is made in it, on the primary, so a change the replica
	// does not have yet is not missed.
	tx       pgx.Tx
	event    Event
	actor    *Actor
	task     *TaskObject
	taskRead bool
}

// isTask tells whether a change is a task's created or updated, which
// may assign it.
func (e Event) isTask() bool {
	return e == EventTaskCreated || e == EventTaskUpdated
}

// wants tells whether the integration gets an event: its manifest asks
// for it, and it holds the scope it needs.
func (in Integration) wants(e Event) bool {
	return slices.Contains(in.Manifest.Events, e) && e.Allowed(in.Manifest.Scopes)
}

// deliverSource stores the events a change gives an integration: the
// change's own, and task.assigned for a task assigned to its bot.
func (i *Instance) deliverSource(
	ctx context.Context,
	tx pgx.Tx,
	q repository.TXQuerier,
	in Integration,
	s *source,
) error {
	obj, ok, err := i.objectFor(ctx, q, in, s)
	if err != nil || !ok {
		return err
	}
	if in.wants(s.event) {
		if _, err = i.storeEvent(ctx, tx, in, newEvent{
			event: s.event, actor: s.actor, object: obj, changes: s.msg.Changes, at: s.msg.At, source: &s.envelope,
		}); err != nil {
			return err
		}
	}
	if assignedTo(s, in.Bot) && in.wants(EventTaskAssigned) {
		_, err = i.storeEvent(ctx, tx, in, newEvent{
			event: EventTaskAssigned, actor: s.actor, object: obj, at: s.msg.At, source: &s.envelope,
		})
	}
	return err
}

// assignedTo tells whether a change assigned its task to the bot: a task
// created assigned to it, or its assignee changed to it.
func assignedTo(s *source, bot types.IDV7) bool {
	if s.task == nil || !s.task.Assignee.Valid || s.task.Assignee.IDV7 != bot {
		return false
	}
	return s.event == EventTaskCreated ||
		s.event == EventTaskUpdated && slices.Contains(s.msg.Changes, detailAssignee)
}

// objectFor gives what changed as the integration's bot sees it, and
// whether it sees it at all: as a plain member would, never in an
// encrypted chat.
func (i *Instance) objectFor(
	ctx context.Context,
	q repository.TXQuerier,
	in Integration,
	s *source,
) (any, bool, error) {
	ws := s.msg.WorkspaceID
	switch s.event {
	case EventTaskCreated, EventTaskUpdated, EventTaskDeleted, EventTaskCommented:
		return i.taskFor(ctx, q, in, s)
	case EventMessageCreated, EventMessageUpdated, EventMessageDeleted, EventMessageAction,
		EventFormOpened, EventFormSubmitted, EventChatMemberAdded, EventChatMemberRemoved:
		return i.chatFor(ctx, q, in, s)
	case EventPageCreated, EventPageUpdated, EventPageCommented, EventPageApproved:
		return i.pageFor(ctx, in, s)
	case EventEventCreated, EventEventUpdated, EventEventInvited:
		if s.event == EventEventInvited && !slices.Contains(s.msg.Users, in.Bot) {
			return nil, false, nil
		}
		e, sees, err := i.calendarEvents.EventForBot(ctx, s.tx, ws, in.Bot, s.msg.ObjectID)
		if err != nil || !sees {
			return nil, false, err
		}
		return e, true, nil
	case EventFileCreated, EventFileDeleted:
		// A library file: every member sees it.
		return s.msg.Data, len(s.msg.Data) > 0, nil
	case EventBotMentioned:
		return i.mentionFor(ctx, q, in, s)
	case EventCallInvited, EventCallConsentChanged, EventCallBotRemoved, EventCallEnded:
		// Written for the bot it names, which is in the call or invited.
		return s.msg.Data, len(s.msg.Data) > 0, nil
	case EventTaskAssigned, EventInstallationUpdated, EventInstallationDeleted:
		// Not changes of the workspace: task.assigned comes with a
		// task's, the others from the integrations themselves.
		return nil, false, nil
	default:
		return nil, false, nil
	}
}

// taskFor gives a task's change as a bot sees it: in a public project, or
// a private one it is a member of.
func (i *Instance) taskFor(ctx context.Context, q repository.TXQuerier, in Integration, s *source) (any, bool, error) {
	if !s.msg.ScopeID.Valid {
		return nil, false, nil
	}
	sees, err := q.IntegrationBotSeesProject(ctx, &repository.IntegrationBotSeesProjectParams{
		Project: s.msg.ScopeID.IDV7, Workspace: s.msg.WorkspaceID, Bot: in.Bot,
	})
	if err != nil {
		return nil, false, db.Error(err)
	}
	if !sees {
		return nil, false, nil
	}
	if s.event == EventTaskDeleted {
		return TaskRefObject{ID: s.msg.ObjectID, Project: s.msg.ScopeID.IDV7}, true, nil
	}
	if err = readTask(ctx, q, s); err != nil || s.task == nil {
		return nil, false, err
	}
	if s.event == EventTaskCommented {
		var d struct {
			Thread *types.IDV7 `json:"thread"`
		}
		_ = json.Unmarshal(s.msg.Data, &d)
		return TaskCommentObject{Task: *s.task, Thread: d.Thread}, true, nil
	}
	return *s.task, true, nil
}

// chatFor gives a chat's change as a bot sees it: in a chat it is a
// member of (or just left), never a private (encrypted) one.
func (i *Instance) chatFor(ctx context.Context, q repository.TXQuerier, in Integration, s *source) (any, bool, error) {
	if !s.msg.ScopeID.Valid {
		return nil, false, nil
	}
	chat := s.msg.ScopeID.IDV7
	sees, err := botSeesChat(ctx, q, in, s)
	if err != nil {
		return nil, false, err
	}
	if !sees && s.event == EventChatMemberRemoved && slices.Contains(s.msg.Users, in.Bot) {
		private, perr := q.IntegrationChatIsPrivate(ctx, &repository.IntegrationChatIsPrivateParams{
			Workspace: s.msg.WorkspaceID, Chat: chat,
		})
		if perr != nil && !db.IsErrNotFound(perr) {
			return nil, false, db.Error(perr)
		}
		sees = perr == nil && !private
	}
	if !sees {
		return nil, false, nil
	}
	if s.event == EventChatMemberAdded || s.event == EventChatMemberRemoved {
		return ChatMembersObject{Chat: chat, Users: nonNil(s.msg.Users)}, true, nil
	}
	return s.msg.Data, len(s.msg.Data) > 0, nil
}

// pageFor gives a page's change as a bot sees it: a page it may view.
func (i *Instance) pageFor(ctx context.Context, in Integration, s *source) (any, bool, error) {
	page, sees, err := i.pages.PageForBot(ctx, s.tx, s.msg.WorkspaceID, in.Bot, s.msg.ObjectID)
	if err != nil || !sees {
		return nil, false, err
	}
	var data struct {
		Version  *int32          `json:"version"`
		Thread   types.IDV7      `json:"thread"`
		Comment  types.IDV7      `json:"comment"`
		Approval json.RawMessage `json:"approval"`
	}
	if len(s.msg.Data) > 0 {
		_ = json.Unmarshal(s.msg.Data, &data)
	}
	page.Version = data.Version
	if s.event == EventPageCommented {
		return PageCommentObject{Page: page, Thread: data.Thread, Comment: data.Comment}, true, nil
	}
	if s.event == EventPageApproved {
		return PageApprovalObject{Page: page, Approval: data.Approval}, true, nil
	}
	return page, true, nil
}

// mentionFor gives a mention ([EventBotMentioned]) as a bot mentioned
// sees it: a message in a chat it is a member of (never a private one),
// with chats:read; a comment on a task it sees, with tasks:read; a
// comment on a page it may view, with pages:read.
func (i *Instance) mentionFor(
	ctx context.Context,
	q repository.TXQuerier,
	in Integration,
	s *source,
) (any, bool, error) {
	if !slices.Contains(s.msg.Users, in.Bot) {
		return nil, false, nil
	}
	var d mentionSource
	if err := json.Unmarshal(s.msg.Data, &d); err != nil {
		i.logger.Warn("ignored a mention without its data", zap.Error(err))
		return nil, false, nil
	}
	obj := MentionObject{Where: d.Where, Text: d.Text, Mentions: nonNil(d.Mentions), Author: d.Author}
	var sees bool
	var err error
	switch d.Where {
	case integrationevents.MentionInMessage:
		sees, err = mentionInMessage(ctx, q, in, s, d, &obj)
	case integrationevents.MentionInTaskComment:
		sees, err = mentionInTask(ctx, q, in, s, d, &obj)
	case integrationevents.MentionInPageComment:
		sees, err = i.mentionInPage(ctx, in, s, d, &obj)
	}
	if err != nil || !sees {
		return nil, false, err
	}
	return obj, true, nil
}

// actorOf reads who made a change: a person or a bot; nil for none.
func (i *Instance) actorOf(ctx context.Context, q repository.TXQuerier, id types.NullIDV7) (*Actor, error) {
	if !id.Valid {
		return nil, nil
	}
	kind, err := q.SelectIntegrationActorKind(ctx, id.IDV7)
	if db.IsErrNotFound(err) {
		return &Actor{ID: id.IDV7, Kind: ActorPerson}, nil
	}
	if err != nil {
		return nil, db.Error(err)
	}
	return &Actor{ID: id.IDV7, Kind: string(kind)}, nil
}

// newEvent is an event to store for an integration.
type newEvent struct {
	event   Event
	actor   *Actor
	object  any
	changes []string
	at      time.Time
	// source is the message it came from, so it is stored once.
	source *types.IDV7
}

// storeEvent stores an event for an integration, under its row's lock so
// its events commit in the order of their ids, with its webhook delivery
// when it has a webhook; the oldest deliveries waiting past its backlog
// are dropped. It answers the event's id; zero when the same message
// already stored it.
func (i *Instance) storeEvent(ctx context.Context, tx pgx.Tx, in Integration, e newEvent) (types.IDV7, error) {
	q := i.db.Write().GetRepository().WithTx(tx)
	if err := q.LockIntegrationForEvents(ctx, in.ID); err != nil {
		return types.IDV7{}, db.Error(err)
	}
	object, err := json.Marshal(e.object)
	if err != nil {
		return types.IDV7{}, fmt.Errorf("failed to encode an event's object: %w", err)
	}
	payload, err := json.Marshal(Payload{
		Type: e.event, Time: e.at.UTC(), Integration: in.ID, Workspace: in.Workspace, Actor: e.actor,
		Object: object, Changes: e.changes,
	})
	if err != nil {
		return types.IDV7{}, fmt.Errorf("failed to encode an event: %w", err)
	}
	id, err := q.InsertIntegrationEvent(ctx, &repository.InsertIntegrationEventParams{
		Integration: in.ID, Workspace: in.Workspace, EventType: string(e.event), Payload: payload,
		Source: types.NewNullIDV7FromIDV7(e.source),
	})
	if db.IsErrNotFound(err) {
		return types.IDV7{}, nil // stored when the same message was handled before
	}
	if err != nil {
		return types.IDV7{}, db.Error(err)
	}
	EventsStoredTotal.Inc(string(e.event))
	if err = i.announceEvent(ctx, tx, in, id); err != nil {
		return types.IDV7{}, err
	}
	if in.Manifest.WebhookURL == "" {
		return id, nil
	}
	if err = q.InsertIntegrationDelivery(ctx, &repository.InsertIntegrationDeliveryParams{
		Event: id, Integration: in.ID,
	}); err != nil {
		return types.IDV7{}, db.Error(err)
	}
	keep, err := i.wsSettings.Int(ctx, in.Workspace, WorkspaceWebhookBacklog)
	if err != nil {
		return types.IDV7{}, fmt.Errorf("failed to read the webhook backlog: %w", err)
	}
	dropped, err := q.DropIntegrationBacklog(ctx, &repository.DropIntegrationBacklogParams{
		Integration: in.ID, Keep: int32(min(keep, MaxWebhookBacklog)),
	})
	if err != nil {
		return types.IDV7{}, db.Error(err)
	}
	if dropped > 0 {
		DeliveriesDroppedTotal.Add(float64(dropped), dropBacklog)
		i.logger.Debug("dropped webhook deliveries past the backlog",
			zap.String("integration", in.ID.String()), zap.Int64("count", dropped))
	}
	i.wake()
	return id, nil
}

// registerSourceHandler handles the changes integrations hear about.
func (i *Instance) registerSourceHandler() error {
	return i.broker.RegisterHandler(handlerSource, broker.ChannelNormal, messages.TypeIntegrationSource,
		i.HandleSource)
}

// unregisterSourceHandler stops handling them.
func (i *Instance) unregisterSourceHandler() {
	i.broker.UnregisterHandler(handlerSource, broker.ChannelNormal, messages.TypeIntegrationSource)
}

// forgetListening drops whether the workspace has integrations from the
// cache, for integrationevents to read it again.
func (i *Instance) forgetListening(ctx context.Context, workspace types.IDV7) {
	i.cache.Delete(ctx, integrationevents.ListeningKey(workspace))
}

// botSeesChat tells whether the bot sees the chat of a change: it is a
// member of it, and it is not private.
func botSeesChat(ctx context.Context, q repository.TXQuerier, in Integration, s *source) (bool, error) {
	sees, err := q.IntegrationBotSeesChat(ctx, &repository.IntegrationBotSeesChatParams{
		Bot: in.Bot, Workspace: s.msg.WorkspaceID, Chat: s.msg.ScopeID.IDV7,
	})
	if err != nil {
		return false, db.Error(err)
	}
	return sees, nil
}

// readTask reads the task of a change once for every integration: nil
// when it is gone.
func readTask(ctx context.Context, q repository.TXQuerier, s *source) error {
	if s.taskRead {
		return nil
	}
	s.taskRead = true
	row, err := q.SelectIntegrationTask(ctx, s.msg.ObjectID)
	switch {
	case db.IsErrNotFound(err):
		return nil
	case err != nil:
		return db.Error(err)
	}
	s.task = new(taskObject(row))
	return nil
}

// mentionInMessage fills a mention in a message, and tells whether the
// bot sees it: in a chat it is a member of, with chats:read.
func mentionInMessage(
	ctx context.Context,
	q repository.TXQuerier,
	in Integration,
	s *source,
	d mentionSource,
	obj *MentionObject,
) (bool, error) {
	if !Grants(in.Manifest.Scopes, ScopeChatsRead) || !s.msg.ScopeID.Valid || len(d.Message) == 0 {
		return false, nil
	}
	sees, err := botSeesChat(ctx, q, in, s)
	if err != nil || !sees {
		return false, err
	}
	obj.Chat, obj.ThreadRoot, obj.Message = &s.msg.ScopeID.IDV7, d.ThreadRoot, d.Message
	return true, nil
}

// mentionInTask fills a mention in a task comment, and tells whether the
// bot sees it: a task of a project it sees, with tasks:read.
func mentionInTask(
	ctx context.Context,
	q repository.TXQuerier,
	in Integration,
	s *source,
	d mentionSource,
	obj *MentionObject,
) (bool, error) {
	if !Grants(in.Manifest.Scopes, ScopeTasksRead) || !s.msg.ScopeID.Valid {
		return false, nil
	}
	sees, err := q.IntegrationBotSeesProject(ctx, &repository.IntegrationBotSeesProjectParams{
		Project: s.msg.ScopeID.IDV7, Workspace: s.msg.WorkspaceID, Bot: in.Bot,
	})
	if err != nil {
		return false, db.Error(err)
	}
	if !sees {
		return false, nil
	}
	if err = readTask(ctx, q, s); err != nil || s.task == nil {
		return false, err
	}
	obj.Project, obj.Task, obj.Thread, obj.Comment = &s.task.Project, s.task, d.Thread, d.Comment
	return true, nil
}

// mentionInPage fills a mention in a page comment, and tells whether the
// bot sees it: a page it may view, with pages:read.
func (i *Instance) mentionInPage(
	ctx context.Context,
	in Integration,
	s *source,
	d mentionSource,
	obj *MentionObject,
) (bool, error) {
	if !Grants(in.Manifest.Scopes, ScopePagesRead) {
		return false, nil
	}
	page, sees, err := i.pages.PageForBot(ctx, s.tx, s.msg.WorkspaceID, in.Bot, s.msg.ObjectID)
	if err != nil || !sees {
		return false, err
	}
	obj.Page, obj.Thread, obj.Comment = &page, d.Thread, d.Comment
	return true, nil
}
