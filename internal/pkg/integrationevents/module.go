// Package integrationevents publishes the changes of a workspace its
// integrations may hear about (a task updated, a message posted...), in
// the transaction of each change, for the integrations package to turn
// into the events of the integrations allowed to see them. See README.md.
package integrationevents

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/pkg/types"
)

// The changes, named as the integrations' events.
const (
	TaskCreated    = "task.created"
	TaskUpdated    = "task.updated"
	TaskDeleted    = "task.deleted"
	TaskCommented  = "task.commented"
	MessageCreated = "message.created"
	MessageUpdated = "message.updated"
	MessageDeleted = "message.deleted"
	// MessageAction is a member who used an action of a bot's message, for
	// the bot among the users it is about.
	MessageAction = "message.action"
	// FormOpened and FormSubmitted are a member who opened or submitted a
	// form of a bot, for the bot among the users they are about.
	FormOpened        = "form.opened"
	FormSubmitted     = "form.submitted"
	ChatMemberAdded   = "chat.member_added"
	ChatMemberRemoved = "chat.member_removed"
	PageCreated       = "page.created"
	PageUpdated       = "page.updated"
	PageCommented     = "page.commented"
	PageApproved      = "page.approved"
	EventCreated      = "event.created"
	EventUpdated      = "event.updated"
	EventInvited      = "event.invited"
	FileCreated       = "file.created"
	FileDeleted       = "file.deleted"
	// CallInvited and the other changes of calls are for the bots among the
	// users they are about.
	CallInvited        = "call.invited"
	CallConsentChanged = "call.consent_changed"
	CallBotRemoved     = "call.bot_removed"
	CallEnded          = "call.ended"
	// BotMentioned is members mentioned in a message or a comment: the
	// integrations whose bot is among them hear about it.
	BotMentioned = "bot.mentioned"
)

// Where a mention ([BotMentioned]) was written.
const (
	MentionInMessage     = "message"
	MentionInTaskComment = "task_comment"
	MentionInPageComment = "page_comment"
)

// What a task or page update changed, besides the activities' details.
const (
	ChangeArchived  = "archived"
	ChangeCompleted = "completed"
	ChangeClosed    = "closed"
	ChangeContent   = "content"
	ChangeName      = "name"
	ChangeLocation  = "location"
	ChangeTrashed   = "trashed"
	ChangeRestored  = "restored"
)

const (
	// listeningTTL is how long whether a workspace has integrations is
	// cached when it has; integrations drops the key when theirs change.
	listeningTTL = 10 * time.Minute
	// quietTTL is how long it is cached when it has none.
	quietTTL = time.Minute
)

// Module is the fx module of the changes published for integrations.
var Module = fx.Module("integrationevents",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*broker.Instance)),
	)),
)

// Change is a change of a workspace its integrations may hear about.
type Change struct {
	// Workspace is where it happened; zero for a task's, read from its
	// project (Scope).
	Workspace types.IDV7
	// Type is the integration event, e.g. [TaskUpdated].
	Type string
	// Actor is who made the change; nil for the user of the context, if
	// any (a REST request's), unless NoActor.
	Actor *types.IDV7
	// NoActor tells no user made the change, whoever the context names: a
	// guest may open their link in the browser of a member.
	NoActor bool
	// Scope holds the object: its project, chat or calendar.
	Scope *types.IDV7
	// Object is what changed.
	Object types.IDV7
	// Users are the users the change is about (members added to a chat,
	// people invited).
	Users []types.IDV7
	// Changes names what an update changed.
	Changes []string
	// Data is the object, when the change has it at hand; encoded as JSON.
	Data any
}

// Mention is the data of a [BotMentioned] change: the content that
// mentions members, and where it is, for the bots mentioned to answer.
type Mention struct {
	// Where is [MentionInMessage], [MentionInTaskComment] or
	// [MentionInPageComment].
	Where string `json:"where"`
	// Text is the content in Markdown, member mentions written
	// `<@user id>` as in chat messages.
	Text string `json:"text"`
	// Mentions are the members the content mentions, by id.
	Mentions []types.IDV7 `json:"mentions"`
	// Author wrote the content; nil once their account is gone.
	Author *types.IDV7 `json:"author"`
	// ThreadRoot is, for a message, the thread to answer in: the
	// message's thread root, or the message itself.
	ThreadRoot *types.IDV7 `json:"thread_root,omitempty"`
	// Message is, for a message, the message as message.* changes carry
	// it.
	Message any `json:"message,omitempty"`
	// Thread and Comment are, for a comment, its thread and itself.
	Thread  *types.IDV7 `json:"thread,omitempty"`
	Comment *types.IDV7 `json:"comment,omitempty"`
}

// Instance publishes the changes.
type Instance struct {
	broker Broker
	cache  cachestore.Storer
	db     db.Handler
	logger *zap.Logger
}

// New creates the publisher. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(b Broker, cache cachestore.Storer, handler db.Handler, logger *zap.Logger) *Instance {
	return &Instance{broker: b, cache: cache, db: handler, logger: log.ComponentLogger(logger, "integrationevents")}
}

// ListeningKey is the cache key telling whether a workspace has
// integrations; integrations deletes it when theirs change.
func ListeningKey(workspace types.IDV7) string {
	return "integrations:listening:" + workspace.String()
}

// Publish writes a change to the outbox in its transaction (none: on its
// own), on the normal channel, so it is handled once after the commit.
// Nothing is written for a workspace without integrations.
func (i *Instance) Publish(ctx context.Context, tx pgx.Tx, c Change) error {
	if c.Workspace.Zero() {
		if c.Scope == nil {
			return fmt.Errorf("integration change %s without workspace", c.Type)
		}
		scope, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx).
			SelectProjectLiveScope(ctx, *c.Scope)
		if err != nil {
			i.logger.Warn("failed to read the project of a change", zap.Error(err))
			return db.Error(err)
		}
		c.Workspace = scope.Workspace
	}
	if !i.listening(ctx, c.Workspace) {
		ChangesSkippedTotal.Inc(c.Type)
		return nil
	}
	actor := c.Actor
	if actor == nil && !c.NoActor {
		actor = authctx.GetUserID(ctx)
	}
	msg := &messages.IntegrationSource{
		WorkspaceID: c.Workspace,
		Event:       c.Type,
		ActorID:     types.NewNullIDV7FromIDV7(actor),
		ScopeID:     types.NewNullIDV7FromIDV7(c.Scope),
		ObjectID:    c.Object,
		Users:       c.Users,
		Changes:     c.Changes,
		At:          time.Now(),
	}
	if c.Data != nil {
		data, err := json.Marshal(c.Data)
		if err != nil {
			return fmt.Errorf("failed to encode an integration change: %w", err)
		}
		msg.Data = data
	}
	var opts []broker.PublishOption
	if tx != nil {
		opts = append(opts, broker.WithTX(tx))
	}
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal, msg, opts...); err != nil {
		return fmt.Errorf("failed to publish an integration change: %w", err)
	}
	ChangesPublishedTotal.Inc(c.Type)
	return nil
}

// listening tells whether a workspace has integrations in place, cached.
// When it cannot tell, it says yes: the integrations package filters
// anyway.
func (i *Instance) listening(ctx context.Context, workspace types.IDV7) bool {
	key := ListeningKey(workspace)
	var cached bool
	if i.cache.Get(ctx, key, &cached) == nil {
		return cached
	}
	// On the primary: the replica may not have an integration just added.
	has, err := i.db.Write().GetRepository().WorkspaceHasIntegrations(ctx, workspace)
	if err != nil {
		i.logger.Warn("failed to read whether a workspace has integrations", zap.Error(err))
		return true
	}
	ttl := quietTTL
	if has {
		ttl = listeningTTL
	}
	if err = i.cache.Set(ctx, key, has, ttl); err != nil {
		i.logger.Debug("failed to cache whether a workspace has integrations", zap.Error(err))
	}
	return has
}
