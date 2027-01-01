package chats

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/integration/forms"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrBotOnlySends is returned when writing to a bot that reads nothing
	// in its direct chats. It is an [ErrReadOnly].
	ErrBotOnlySends = fmt.Errorf("%w: its bot only sends messages", ErrReadOnly)
	// ErrActionsNotAllowed is returned when someone else than an
	// integration's bot puts actions on a message.
	ErrActionsNotAllowed = errors.New("only bots put actions on their messages")
	// ErrDimmedNotAllowed is returned when dimming a message that is not one
	// of an integration's bot, or that is a poll or encrypted.
	ErrDimmedNotAllowed = errors.New("only bots dim their messages, but polls")
	// ErrNoSuchAction is returned for an action the message does not have,
	// or that is not a callback.
	ErrNoSuchAction = errors.New("no such action")
	// ErrActionOver is returned for an action that expired, or that works
	// once and was used.
	ErrActionOver = errors.New("the action can no longer be used")
	// ErrActionUnheard is returned when the bot does not hear of its
	// actions now: its integration is off, not set up, or no longer asks
	// for the event, or the bot is no longer in the chat.
	ErrActionUnheard = errors.New("the bot does not answer")
)

// InvalidActionsError tells what is wrong with the actions of a message.
type InvalidActionsError struct {
	Problems []string
}

// Error implements error.
func (e *InvalidActionsError) Error() string {
	return "invalid actions: " + strings.Join(e.Problems, "; ")
}

const (
	// MaxActions is the most actions of a message.
	MaxActions = 5
	// MaxActionNameLength bounds an action's name, in characters, per
	// language.
	MaxActionNameLength = 64
	// MaxActionKeyLength bounds the key of a callback, in bytes.
	MaxActionKeyLength = 128
	// maxActionURLLength bounds the link of an action.
	maxActionURLLength = 2048
)

// ActionStyle is how an action's button looks: plain when empty.
type ActionStyle string

// The styles.
const (
	ActionStylePrimary ActionStyle = "primary"
	ActionStyleDanger  ActionStyle = "danger"
	ActionStyleInfo    ActionStyle = "info"
)

// ActionTargetType is what using an action does.
type ActionTargetType string

// The targets. The first five open an item of the workspace, by its id.
const (
	ActionPage    ActionTargetType = "page"
	ActionTask    ActionTargetType = "task"
	ActionChat    ActionTargetType = "chat"
	ActionEvent   ActionTargetType = "event"
	ActionProject ActionTargetType = "project"
	// ActionURL opens an https address out of BusyPeople.
	ActionURL ActionTargetType = "url"
	// ActionSettings opens the integration's own settings, and
	// ActionIntegration its page in BusyPeople: for workspace admins, others
	// are not shown the action.
	ActionSettings    ActionTargetType = "settings"
	ActionIntegration ActionTargetType = "integration"
	// ActionReminders opens the reader's reminders.
	ActionReminders ActionTargetType = "reminders"
	// ActionCallback tells the bot who used the action (message.action).
	ActionCallback ActionTargetType = "callback"
	// ActionForm opens a form of the bot ([Instance.OpenForm]).
	ActionForm ActionTargetType = "form"
)

// Action is a button under a bot's message.
type Action struct {
	// Name is what it shows, by locale, en_US required: a message is sent
	// to everyone at once, so clients choose the language.
	Name  integrations.LocalizedText `json:"name"`
	Style ActionStyle                `json:"style,omitempty"`
	// Icon only decorates the name; none when nil.
	Icon *forms.Icon `json:"icon,omitempty"`
	// Target is what it does; none when Disabled.
	Target ActionTarget `json:"target,omitzero"`
	// Disabled only shows the name: the button does nothing.
	Disabled bool `json:"disabled,omitempty"`
	// ExpiresAt is when it stops working; nil for never.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// Once makes a callback work for the first person who uses it only, and
	// a form for the first who completes it.
	Once bool `json:"once,omitempty"`
	// Used is who used an action that works once, set by the server.
	Used *ActionUse `json:"used,omitempty"`
}

// ActionTarget is what using an action does.
type ActionTarget struct {
	Type ActionTargetType `json:"type"`
	// ID is the item to open.
	ID *types.IDV7 `json:"id,omitempty"`
	// URL is the address to open.
	URL string `json:"url,omitempty"`
	// Key names a callback or a form for its bot, unique in the message.
	Key string `json:"key,omitempty"`
	// Form is the first form, when the action has it: the bot is asked for
	// it otherwise. Its context is only for the bot ([payloadForApps]).
	Form *forms.Form `json:"form,omitempty"`
	// RawForm is the form as sent, which [Instance.Send] and
	// [Instance.EditMessage] read into Form.
	RawForm json.RawMessage `json:"-"`
	// Number is the number of a task, and Calendar the calendar of an
	// event, for clients to link to them; set by the server.
	Number   int64       `json:"number,omitempty"`
	Calendar *types.IDV7 `json:"calendar,omitempty"`
}

// ActionUse is who used an action, and when.
type ActionUse struct {
	By types.IDV7 `json:"by"`
	At time.Time  `json:"at"`
}

// EventLocator gives the calendar of an event a bot sees, read in tx (on
// the primary); false when it does not see it.
type EventLocator func(ctx context.Context, tx pgx.Tx, workspace, bot, event types.IDV7) (types.IDV7, bool, error)

// SetEventLocator sets how the events that actions open are found. The
// calendars, which use the chats, set it.
func (i *Instance) SetEventLocator(f EventLocator) {
	i.eventLocator.Store(&f)
}

// UseAction uses a callback of a bot's message, as a member of its chat: the
// bot hears about it (message.action). One that works once is then marked as
// used by them, for everyone. [ErrNoSuchAction], [ErrActionOver],
// [ErrActionUnheard]; [ErrForbidden] for a bot.
func (i *Instance) UseAction(
	ctx context.Context,
	workspace, chat, message types.IDV7,
	key string,
	actor Actor,
	tx ...pgx.Tx,
) error {
	if actor.Bot {
		// A bot never drives another one, as with mentions.
		return ErrForbidden
	}
	if err := i.workHours.Check(ctx, workspace, actor.User, workhours.Chat); err != nil {
		return err
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	c, row, err := i.lockOnMessage(ctx, o, workspace, chat, message, actor)
	if err != nil {
		return err
	}
	if row.DeletedAt.Valid {
		return ErrMessageDeleted
	}
	now := time.Now()
	payload, action, err := usableAction(row, ActionCallback, key, now)
	if err != nil {
		return err
	}
	bot := row.Author.IDV7
	if _, err = i.checkHeard(ctx, o, workspace, chat, bot, integrations.Integration.HearsActions); err != nil {
		return err
	}
	var msg Message
	if action.Once {
		action.Used = &ActionUse{By: actor.User, At: now}
		msg, err = i.saveActions(ctx, o, c, message, payload)
	} else {
		msg, err = i.withFiles(ctx, o, workspace, messageFromDB(row, false))
	}
	if err != nil {
		return err
	}
	if err = i.integrations.Publish(ctx, o.tx, integrationevents.Change{
		Workspace: workspace, Type: integrationevents.MessageAction, Actor: &actor.User, Scope: &chat,
		Object: message, Users: []types.IDV7{bot},
		Data: integrations.MessageActionObject{Key: key, Chat: chat, Message: msg},
	}); err != nil {
		return fmt.Errorf("failed to tell a bot about an action: %w", err)
	}
	if err = o.commit(ctx); err != nil {
		return err
	}
	MessagesActionsTotal.Inc()
	return nil
}

// saveActions stores the actions of a message, and tells the chat.
func (i *Instance) saveActions(
	ctx context.Context,
	o *op,
	c *Chat,
	message types.IDV7,
	payload messagePayload,
) (Message, error) {
	raw, err := payload.encode()
	if err != nil {
		return Message{}, err
	}
	row, err := o.q.UpdateChatMessagePayload(ctx, &repository.UpdateChatMessagePayloadParams{
		Payload: raw, Workspace: c.Workspace, ID: message,
	})
	if err != nil {
		i.logger.Warn("failed to mark an action as used", zap.Error(err))
		return Message{}, db.Error(err)
	}
	msg, err := i.withFiles(ctx, o, c.Workspace, messageFromDB(row, false))
	if err != nil {
		return Message{}, err
	}
	return msg, o.appendEvent(ctx, c.Workspace, c.ID, EventMessageUpdated, msg, nil, nil)
}

// checkHeard checks that a bot hears now of what people do with its
// messages in a chat, as hears tells, and gives its integration. The chat is
// locked: a bot that sees it here is not removed before the change is made.
func (i *Instance) checkHeard(
	ctx context.Context,
	o *op,
	workspace, chat, bot types.IDV7,
	hears func(integrations.Integration) bool,
) (integrations.Integration, error) {
	in, err := i.callBots.BotIntegration(ctx, workspace, bot, o.tx)
	if errors.Is(err, integrations.ErrNoSuchIntegration) {
		return in, ErrActionUnheard
	}
	if err != nil {
		return in, fmt.Errorf("failed to read the integration of a bot: %w", err)
	}
	if !hears(in) {
		return in, ErrActionUnheard
	}
	// As the events are filtered: what a bot that does not see the chat is
	// told would be dropped.
	sees, err := o.q.IntegrationBotSeesChat(ctx, &repository.IntegrationBotSeesChatParams{
		Bot: bot, Workspace: workspace, Chat: chat,
	})
	if err != nil {
		i.logger.Warn("failed to check that a bot is in a chat", zap.Error(err))
		return in, db.Error(err)
	}
	if !sees {
		return in, ErrActionUnheard
	}
	err = i.callBots.Availability(ctx, workspace)
	if errors.Is(err, integrations.ErrUnavailable) {
		return in, ErrActionUnheard
	}
	if err != nil {
		return in, fmt.Errorf("failed to read whether integrations are on: %w", err)
	}
	return in, nil
}

// checkBotReads refuses what a person writes in a direct chat with a bot
// that only sends messages.
func (i *Instance) checkBotReads(ctx context.Context, tx pgx.Tx, c *Chat, actor Actor) error {
	if actor.Bot || c.Kind != repository.ChatKindDirect || c.Visibility == repository.ChatVisibilityPrivate {
		return nil
	}
	bot := otherOf(c, actor.User)
	if bot == nil {
		return nil
	}
	in, err := i.callBots.BotIntegration(ctx, c.Workspace, *bot, asTxs(tx)...)
	if errors.Is(err, integrations.ErrNoSuchIntegration) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to read the integration of a bot: %w", err)
	}
	if in.OnlySends() {
		return ErrBotOnlySends
	}
	return nil
}

// checkActionTargets checks, for the bot that writes a message, that it may
// use each of its actions: it sees the items they open, and has what the
// others need. It fills in what clients need to link to the items.
func (i *Instance) checkActionTargets(ctx context.Context, o *op, c *Chat, actions []Action, actor Actor) error {
	if len(actions) == 0 {
		return nil
	}
	in, err := i.callBots.BotIntegration(ctx, c.Workspace, actor.User, o.tx)
	if errors.Is(err, integrations.ErrNoSuchIntegration) {
		return ErrActionsNotAllowed
	}
	if err != nil {
		return fmt.Errorf("failed to read the integration of a bot: %w", err)
	}
	var problems []string
	for n := range actions {
		problem, terr := i.checkTarget(ctx, o, c.Workspace, in, &actions[n].Target, actor)
		if terr != nil {
			return terr
		}
		if problem != "" {
			problems = append(problems, fmt.Sprintf("actions[%d].target: %s", n, problem))
		}
	}
	if len(problems) > 0 {
		return &InvalidActionsError{Problems: problems}
	}
	return nil
}

// checkTarget tells what keeps the bot of an integration from using a
// target, empty when nothing does.
func (i *Instance) checkTarget(
	ctx context.Context,
	o *op,
	workspace types.IDV7,
	in integrations.Integration,
	t *ActionTarget,
	actor Actor,
) (string, error) {
	switch t.Type {
	case ActionCallback:
		if !in.HearsActions() {
			return "the manifest must ask for the event message.action", nil
		}
	case ActionSettings:
		if in.Manifest.SettingsURL == "" {
			return "the manifest has no settings_url", nil
		}
	case ActionForm:
		return i.checkFormTarget(ctx, o, workspace, in, t, actor)
	case ActionURL, ActionIntegration, ActionReminders:
	case ActionPage, ActionTask, ActionChat, ActionEvent, ActionProject:
		sees, err := i.locate(ctx, o, workspace, t, actor)
		if err != nil {
			return "", err
		}
		if !sees {
			return "the bot sees no such " + string(t.Type), nil
		}
	}
	return "", nil
}

// replaceActions gives what a message carries once its actions are replaced,
// and whether that changes it.
func (i *Instance) replaceActions(
	ctx context.Context,
	o *op,
	c *Chat,
	row *repository.ChatsMessage,
	actions []Action,
	actor Actor,
) ([]byte, bool, error) {
	if err := i.checkActionTargets(ctx, o, c, actions, actor); err != nil {
		return nil, false, err
	}
	payload, err := payloadOf(row)
	if err != nil {
		return nil, false, err
	}
	keepUsed(payload.Actions, actions)
	if sameActions(payload.Actions, actions) {
		return row.Payload, false, nil
	}
	payload.Actions = actions
	raw, err := payload.encode()
	return raw, true, err
}

// dim gives what a message carries once it is dimmed, or no longer is, and
// whether that changes it.
func dim(raw []byte, dimmed bool) ([]byte, bool, error) {
	var payload messagePayload
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, false, fmt.Errorf("failed to decode what a message carries: %w", err)
		}
	}
	if payload.Dimmed == dimmed {
		return raw, false, nil
	}
	payload.Dimmed = dimmed
	out, err := payload.encode()
	return out, true, err
}

// locate tells whether a bot sees the item an action opens, and fills in
// what clients need to link to it.
func (i *Instance) locate(
	ctx context.Context,
	o *op,
	workspace types.IDV7,
	t *ActionTarget,
	actor Actor,
) (bool, error) {
	switch t.Type { //nolint:exhaustive // the other actions open no item
	case ActionPage:
		_, _, err := i.documents.AccessDocumentInTx(ctx, o.tx, workspace, documents.Viewer{User: actor.User}, *t.ID,
			documents.LevelView)
		if errors.Is(err, documents.ErrNoSuchDocument) || errors.Is(err, documents.ErrForbidden) ||
			errors.Is(err, documents.ErrDisabled) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("failed to read the page of an action: %w", err)
		}
		return true, nil
	case ActionTask:
		row, err := o.q.SelectIntegrationTask(ctx, *t.ID)
		if db.IsErrNotFound(err) {
			return false, nil
		}
		if err != nil {
			i.logger.Warn("failed to read the task of an action", zap.Error(err))
			return false, db.Error(err)
		}
		t.Number = row.Number
		return i.seesProject(ctx, o, workspace, row.Project, actor)
	case ActionProject:
		return i.seesProject(ctx, o, workspace, *t.ID, actor)
	case ActionChat:
		_, err := i.Get(ctx, workspace, *t.ID, actor, o.tx)
		if errors.Is(err, ErrNoSuchChat) {
			return false, nil
		}
		return err == nil, err
	case ActionEvent:
		f := i.eventLocator.Load()
		if f == nil {
			return false, nil
		}
		calendar, sees, err := (*f)(ctx, o.tx, workspace, actor.User, *t.ID)
		if err != nil {
			return false, fmt.Errorf("failed to read the event of an action: %w", err)
		}
		if sees {
			t.Calendar = &calendar
		}
		return sees, nil
	}
	return false, nil
}

// seesProject tells whether a bot sees a project of the workspace.
func (i *Instance) seesProject(ctx context.Context, o *op, workspace, project types.IDV7, actor Actor) (bool, error) {
	sees, err := o.q.IntegrationBotSeesProject(ctx, &repository.IntegrationBotSeesProjectParams{
		Project: project, Workspace: workspace, Bot: actor.User,
	})
	if err != nil {
		i.logger.Warn("failed to read the project of an action", zap.Error(err))
		return false, db.Error(err)
	}
	return sees, nil
}

// encode is the payload as stored; nil when it holds nothing.
func (p messagePayload) encode() ([]byte, error) {
	if p.Voice == nil && len(p.Actions) == 0 && !p.Dimmed {
		return nil, nil
	}
	return json.Marshal(p)
}

// payloadOf reads what a text message or a poll carries besides its text.
func payloadOf(r *repository.ChatsMessage) (messagePayload, error) {
	var p messagePayload
	if len(r.Payload) == 0 ||
		r.Kind != repository.ChatMessageKindText && r.Kind != repository.ChatMessageKindPoll {
		return p, nil
	}
	if err := json.Unmarshal(r.Payload, &p); err != nil {
		return p, fmt.Errorf("failed to decode what a message carries: %w", err)
	}
	return p, nil
}

// usableAction gives an action of a bot's message that still works, by its
// type and key, within what the message carries: changing it changes that.
func usableAction(
	row *repository.ChatsMessage,
	t ActionTargetType,
	key string,
	now time.Time,
) (messagePayload, *Action, error) {
	payload, err := payloadOf(row)
	if err != nil {
		return payload, nil, err
	}
	idx := slices.IndexFunc(payload.Actions, func(a Action) bool {
		return a.Target.Type == t && a.Target.Key == key
	})
	if idx < 0 || !row.Author.Valid {
		return payload, nil, ErrNoSuchAction
	}
	action := &payload.Actions[idx]
	if action.Used != nil || action.ExpiresAt != nil && !now.Before(*action.ExpiresAt) {
		return payload, nil, ErrActionOver
	}
	return payload, action, nil
}

// payloadForApps is what a message carries as anyone but its bot gets it:
// without the contexts of its forms.
func payloadForApps(raw []byte) json.RawMessage {
	if !bytes.Contains(raw, []byte(`"context"`)) {
		return raw
	}
	var p messagePayload
	if err := json.Unmarshal(raw, &p); err != nil || len(p.Actions) == 0 {
		// A system message, which has no actions.
		return raw
	}
	for n := range p.Actions {
		if f := p.Actions[n].Target.Form; f != nil {
			p.Actions[n].Target.Form = new(f.ForApp())
		}
	}
	out, err := p.encode()
	if err != nil {
		return nil
	}
	return out
}

// cleanActions checks the actions a bot puts on a message, but what they
// open ([Instance.checkActionTargets]), and gives them as stored.
func cleanActions(actions []Action, actor Actor, now time.Time) ([]Action, error) {
	if len(actions) == 0 {
		return nil, nil
	}
	if !actor.Bot {
		return nil, ErrActionsNotAllowed
	}
	if len(actions) > MaxActions {
		return nil, &InvalidActionsError{Problems: []string{fmt.Sprintf("actions: at most %d", MaxActions)}}
	}
	var problems []string
	keys := map[string]bool{}
	out := make([]Action, 0, len(actions))
	for n, a := range actions {
		field := fmt.Sprintf("actions[%d]", n)
		clean, wrong := cleanAction(a, field, now)
		problems = append(problems, wrong...)
		if key := clean.Target.Key; key != "" {
			if keys[key] {
				problems = append(problems, field+".target: another action has this key")
			}
			keys[key] = true
		}
		out = append(out, clean)
	}
	if len(problems) > 0 {
		return nil, &InvalidActionsError{Problems: problems}
	}
	return out, nil
}

// cleanAction gives an action as stored, and what is wrong with it.
func cleanAction(a Action, field string, now time.Time) (Action, []string) {
	name, problems := a.Name.Checked(field+".name", MaxActionNameLength)
	switch a.Style {
	case "", ActionStylePrimary, ActionStyleDanger, ActionStyleInfo:
	default:
		problems = append(problems, field+".style: primary, danger or info")
	}
	icon, wrong := cleanIcon(a.Icon, field+".icon")
	problems = append(problems, wrong...)
	if a.Disabled {
		if a.Target.Type != "" || a.ExpiresAt != nil || a.Once {
			problems = append(problems, field+".disabled: takes no target, expires_at nor once")
		}
		return Action{Name: name, Style: a.Style, Icon: icon, Disabled: true}, problems
	}
	clean := Action{Name: name, Style: a.Style, Icon: icon, Once: a.Once}
	if a.ExpiresAt != nil {
		clean.ExpiresAt = new(a.ExpiresAt.UTC())
		if !a.ExpiresAt.After(now) {
			problems = append(problems, field+".expires_at: must be in the future")
		}
	}
	if a.Once && a.Target.Type != ActionCallback && a.Target.Type != ActionForm {
		problems = append(problems, field+".once: for a callback or a form only")
	}
	target, problem := cleanTarget(a.Target)
	if problem != "" {
		problems = append(problems, field+".target: "+problem)
	}
	if target.Type == ActionForm && len(a.Target.RawForm) > 0 {
		form, err := forms.ParseAt(field+".target.form", a.Target.RawForm, forms.MaxButtonFormSize)
		if invalid, ok := errors.AsType[*forms.InvalidError](err); ok {
			problems = append(problems, invalid.Problems...)
		}
		target.Form = form
	}
	clean.Target = target
	return clean, problems
}

// cleanIcon gives the icon of an action as stored, and what is wrong with it.
func cleanIcon(icon *forms.Icon, field string) (*forms.Icon, []string) {
	if icon == nil {
		return nil, nil
	}
	var problems []string
	if invalid, ok := errors.AsType[*forms.InvalidError](icon.Validate()); ok {
		for _, p := range invalid.Problems {
			problems = append(problems, field+"."+p)
		}
	}
	return new(icon.Normal()), problems
}

// cleanTarget keeps what a target of its type needs, and tells what is
// wrong with it.
func cleanTarget(t ActionTarget) (ActionTarget, string) {
	out := ActionTarget{Type: t.Type}
	switch t.Type {
	case ActionPage, ActionTask, ActionChat, ActionEvent, ActionProject:
		if t.ID == nil || t.ID.Zero() {
			return out, "id is required"
		}
		out.ID = t.ID
	case ActionURL:
		out.URL = strings.TrimSpace(t.URL)
		u, err := url.Parse(out.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(out.URL) > maxActionURLLength {
			return out, fmt.Sprintf("url must be an https:// address of at most %d characters", maxActionURLLength)
		}
	case ActionCallback, ActionForm:
		if t.Key == "" || len(t.Key) > MaxActionKeyLength || !utf8.ValidString(t.Key) {
			return out, fmt.Sprintf("key is required, of at most %d bytes", MaxActionKeyLength)
		}
		out.Key = t.Key
	case ActionSettings, ActionIntegration, ActionReminders:
	case "":
		return out, "is required, unless the action is disabled"
	default:
		return out, "unknown type"
	}
	return out, ""
}

// keepUsed marks as used the actions that replace others when they work once
// and were used already: the same callback or form, by its key.
func keepUsed(before, after []Action) {
	for n := range after {
		a := &after[n]
		if !a.Once {
			continue
		}
		idx := slices.IndexFunc(before, func(b Action) bool {
			return b.Used != nil && b.Target.Type == a.Target.Type && b.Target.Key == a.Target.Key
		})
		if idx >= 0 {
			a.Used = before[idx].Used
		}
	}
}

// sameActions tells whether actions are those a message has already.
func sameActions(a, b []Action) bool {
	if len(a) != len(b) {
		return false
	}
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(x) == string(y)
}
