package chats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrBotAlreadyInCall is returned when inviting a bot to a call that has
	// one, invited or in it.
	ErrBotAlreadyInCall = errors.New("a bot is in the call already")
	// ErrBotCannotJoinCalls is returned when inviting a member who is not a
	// bot that joins calls.
	ErrBotCannotJoinCalls = errors.New("not a bot that joins calls")
	// ErrBotNotAllowedInCall is returned for a bot in the call of a direct
	// chat, a group or a private chat.
	ErrBotNotAllowedInCall = errors.New("this call takes no bot")
	// ErrNotBotManager is returned when someone else than who started the
	// call, or created its event, invites a bot or removes it.
	ErrNotBotManager = errors.New("only who started the call manages its bot")
	// ErrNoSuchBot is returned for a bot that was never in the call.
	ErrNoSuchBot = errors.New("no such bot in the call")
	// ErrBotGone is returned for a bot that left the call, or whose call
	// ended.
	ErrBotGone = errors.New("the bot left the call")
	// ErrBotInvitationExpired is returned to a bot that joins too late.
	ErrBotInvitationExpired = errors.New("the bot's invitation expired")
	// ErrBotTextsChanged is returned to a bot that joins again with another
	// reason or privacy link: people answered to the first ones.
	ErrBotTextsChanged = errors.New("the reason and the privacy link cannot change during a call")
)

// InvalidBotTextsError tells what is wrong with the reason or the privacy
// link of a bot that joins a call.
type InvalidBotTextsError struct {
	Problems []string
}

// Error implements error.
func (e *InvalidBotTextsError) Error() string {
	return "invalid reason or privacy link: " + strings.Join(e.Problems, "; ")
}

const (
	// BotInvitationTTL is how long an invited bot has to join.
	BotInvitationTTL = time.Minute
	// MaxBotReasonLength bounds why a bot joins, in characters, per
	// language.
	MaxBotReasonLength = 500
	// maxBotLinkLength bounds the link to its privacy terms.
	maxBotLinkLength = 2048
)

// CallBotState is where a bot stands in a call.
type CallBotState string

// The states.
const (
	// CallBotInvited: it has not joined yet.
	CallBotInvited CallBotState = "invited"
	// CallBotListening: it is connected, even if it hears nobody.
	CallBotListening CallBotState = "listening"
	// CallBotDisconnected: it lost its connection, and may come back.
	CallBotDisconnected CallBotState = "disconnected"
)

// CallBotInviter is who invited a bot.
type CallBotInviter struct {
	User types.IDV7 `json:"user"`
	Name string     `json:"name"`
}

// CallBot is an integration's bot invited to a call, or in it.
type CallBot struct {
	// ID is this presence of the bot in the call: another when it is
	// removed, then invited again.
	ID          types.IDV7      `json:"id"`
	User        types.IDV7      `json:"user"`
	Integration types.IDV7      `json:"integration"`
	Name        string          `json:"name"`
	LogoURL     string          `json:"logo_url,omitempty"`
	State       CallBotState    `json:"state"`
	InvitedBy   *CallBotInviter `json:"invited_by,omitempty"`
	InvitedAt   time.Time       `json:"invited_at"`
	// ExpiresAt is when the invitation ends, while it is [CallBotInvited].
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	JoinedAt  *time.Time `json:"joined_at,omitempty"`
}

// CallBotLeft tells which bot left a call, and why.
type CallBotLeft struct {
	ID     types.IDV7                 `json:"id"`
	User   types.IDV7                 `json:"user"`
	Reason repository.ChatCallBotLeft `json:"reason"`
}

// InviteBotParams invites a bot to a call.
type InviteBotParams struct {
	// Bot is the member it is.
	Bot types.IDV7
	// Project is what the call is about, for the bot; nil for none. Who
	// invites must see it.
	Project *types.IDV7
}

// BotInvitation is a bot just invited to a call.
type BotInvitation struct {
	Call Call
	Bot  CallBot
	// ProjectHidden tells the bot does not see the project, which it is not
	// told of.
	ProjectHidden bool
}

// InviteBot invites a bot to a call of a public or closed channel, or of a
// topic, that the actor started. It has [BotInvitationTTL] to join.
func (i *Instance) InviteBot(
	ctx context.Context,
	workspace, chat, id types.IDV7,
	params InviteBotParams,
	actor Actor,
) (BotInvitation, error) {
	o, c, row, err := i.beginOnCall(ctx, workspace, chat, id, actor, nil)
	if err != nil {
		return BotInvitation{}, err
	}
	defer o.rollback(ctx)
	if !managesBots(row, actor.User, false) {
		return BotInvitation{}, ErrNotBotManager
	}
	out, err := i.inviteBot(ctx, o, row, c, params, &actor)
	if err != nil {
		return BotInvitation{}, err
	}
	if err = o.commit(ctx); err != nil {
		return BotInvitation{}, err
	}
	i.setBotRights(ctx, &out.Call, c, actor.User, false)
	return out, nil
}

// RemoveBot removes a bot from a call of a chat that the actor started, or
// cancels its invitation. Nothing to do once it left, or the call ended.
func (i *Instance) RemoveBot(ctx context.Context, workspace, chat, id, bot types.IDV7, actor Actor) error {
	o, _, row, err := i.beginOnCall(ctx, workspace, chat, id, actor, nil)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	if !managesBots(row, actor.User, false) {
		return ErrNotBotManager
	}
	if err = i.removeBot(ctx, o, row, bot, actor.User); err != nil {
		return err
	}
	return o.commit(ctx)
}

// InviteBotToEvent is [Instance.InviteBot] for the call going on of an
// event, which who started it and who created the event (`creator`) may do.
func (i *Instance) InviteBotToEvent(
	ctx context.Context,
	t EventTarget,
	params InviteBotParams,
	actor Actor,
	creator bool,
) (BotInvitation, error) {
	o, err := i.begin(ctx, nil)
	if err != nil {
		return BotInvitation{}, err
	}
	defer o.rollback(ctx)
	row, err := i.lockEventCall(ctx, o, t)
	if err != nil {
		return BotInvitation{}, err
	}
	if !managesBots(row, actor.User, creator) {
		return BotInvitation{}, ErrNotBotManager
	}
	out, err := i.inviteBot(ctx, o, row, nil, params, &actor)
	if err != nil {
		return BotInvitation{}, err
	}
	if err = o.commit(ctx); err != nil {
		return BotInvitation{}, err
	}
	i.setBotRights(ctx, &out.Call, nil, actor.User, creator)
	return out, nil
}

// RemoveBotFromEvent is [Instance.RemoveBot] for the call going on of an
// event.
func (i *Instance) RemoveBotFromEvent(
	ctx context.Context,
	t EventTarget,
	bot types.IDV7,
	actor Actor,
	creator bool,
) error {
	o, err := i.begin(ctx, nil)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	row, err := i.lockEventCall(ctx, o, t)
	if errors.Is(err, ErrNoSuchCall) {
		return nil
	}
	if err != nil {
		return err
	}
	if !managesBots(row, actor.User, creator) {
		return ErrNotBotManager
	}
	if err = i.removeBot(ctx, o, row, bot, actor.User); err != nil {
		return err
	}
	return o.commit(ctx)
}

// SetEventCallRights tells a call of an event what its reader may do with
// its bot; `creator` when they created the event.
func (i *Instance) SetEventCallRights(ctx context.Context, call *Call, reader types.IDV7, creator bool) {
	i.setBotRights(ctx, call, nil, reader, creator)
}

// JoinBotParams lets a bot in the call it is invited to.
type JoinBotParams struct {
	Workspace types.IDV7
	// Bot is its presence in the call, and User the member it is.
	Bot    types.IDV7
	User   types.IDV7
	Device string
	// Reason is why it joins, and PrivacyURL the link to its privacy terms,
	// by locale, en_US required. Only the first time: they may be left out
	// once it joined, and never change.
	Reason     integrations.LocalizedText
	PrivacyURL integrations.LocalizedText
}

// JoinCallAsBot lets a bot in the call it is invited to, or gives it another
// access once it is: after a lost connection, and before its token expires.
func (i *Instance) JoinCallAsBot(ctx context.Context, p JoinBotParams) (CallAccess, BotCall, error) {
	if err := checkDevice(p.Device); err != nil {
		return CallAccess{}, BotCall{}, err
	}
	if err := i.checkCallQuota(ctx, p.Workspace); err != nil {
		return CallAccess{}, BotCall{}, err
	}
	o, c, row, bot, err := i.beginAsBot(ctx, p.Workspace, p.Bot, p.User)
	if err != nil {
		return CallAccess{}, BotCall{}, err
	}
	defer o.rollback(ctx)
	switch {
	case bot.LeftReason.Valid && bot.LeftReason.ChatCallBotLeft == repository.ChatCallBotLeftExpired,
		!bot.JoinedAt.Valid && !row.EndedAt.Valid && time.Now().After(bot.ExpiresAt):
		return CallAccess{}, BotCall{}, ErrBotInvitationExpired
	case bot.LeftAt.Valid, row.EndedAt.Valid:
		return CallAccess{}, BotCall{}, ErrBotGone
	case !takesBots(row, c):
		return CallAccess{}, BotCall{}, ErrBotNotAllowedInCall
	}
	first := !bot.JoinedAt.Valid
	if first {
		bot, err = i.botJoins(ctx, o, bot, p)
	} else {
		err = sameTexts(bot, p)
	}
	if err != nil {
		return CallAccess{}, BotCall{}, err
	}
	calls, err := i.withParticipants(ctx, o.q, row.Workspace, []*repository.ChatsCall{row})
	if err != nil {
		return CallAccess{}, BotCall{}, err
	}
	if first {
		if err = i.tellBots(ctx, o, calls[0], callcontrol.BotChanged{
			Bot: bot.ID, Notify: callcontrol.NotifyRoom,
		}); err != nil {
			return CallAccess{}, BotCall{}, err
		}
	}
	about, err := i.botCall(ctx, o.q, calls[0], bot, true)
	if err != nil {
		return CallAccess{}, BotCall{}, err
	}
	if err = o.commit(ctx); err != nil {
		return CallAccess{}, BotCall{}, err
	}
	access, err := i.callAccess(ctx, calls[0], row.Node, roomDevice{user: bot.User, device: p.Device, bot: bot.ID})
	return access, about, err
}

// LeaveCallAsBot makes a bot leave its call. Nothing to do once it left.
func (i *Instance) LeaveCallAsBot(ctx context.Context, workspace, id, user types.IDV7) error {
	o, _, row, bot, err := i.beginAsBot(ctx, workspace, id, user)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	if err = i.botLeaves(ctx, o, row, bot, repository.ChatCallBotLeftLeft, &user); err != nil {
		return err
	}
	return o.commit(ctx)
}

// RefuseBotParams is a bot refusing the invitation to a call.
type RefuseBotParams struct {
	Workspace types.IDV7
	// Bot is its presence in the call, and User the bot.
	Bot  types.IDV7
	User types.IDV7
	// Reason is why, for who invited it; none when empty.
	Reason integrations.LocalizedText
}

// RefuseCallAsBot makes a bot refuse the invitation to a call, and notifies
// who invited it, with its reason. A bot that joined leaves the call instead,
// which notifies nobody. Nothing to do once it left. [InvalidBotTextsError].
func (i *Instance) RefuseCallAsBot(ctx context.Context, p RefuseBotParams) error {
	var reason integrations.LocalizedText
	if len(p.Reason) > 0 {
		var problems []string
		if reason, problems = p.Reason.Checked("reason", MaxBotReasonLength); len(problems) > 0 {
			return &InvalidBotTextsError{Problems: problems}
		}
	}
	o, c, row, bot, err := i.beginAsBot(ctx, p.Workspace, p.Bot, p.User)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	if row.EndedAt.Valid || bot.LeftAt.Valid {
		return nil
	}
	if err = i.botLeaves(ctx, o, row, bot, repository.ChatCallBotLeftLeft, &p.User); err != nil {
		return err
	}
	if !bot.JoinedAt.Valid {
		if err = i.notifyBotNotJoined(
			ctx,
			o,
			row,
			c,
			bot,
			botNotJoinedData{Refused: true, Reason: reason},
		); err != nil {
			return err
		}
	}
	return o.commit(ctx)
}

// HandleCallBotState saves that a bot reached the SFU of its call, or lost
// it, and tells the call when that changed. Only database errors retry.
func (i *Instance) HandleCallBotState(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.CallBotState](env)
	if err != nil {
		return err
	}
	o, _, row, err := i.beginOnGuestCall(ctx, msg.WorkspaceID, msg.CallID, asTxs(tx))
	if errors.Is(err, ErrNoSuchCall) || errors.Is(err, ErrNoSuchChat) {
		return nil
	}
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	if row.EndedAt.Valid {
		return nil
	}
	if err = i.setBotConnected(ctx, o, row, msg.BotID, msg.Connected, msg.At); err != nil {
		return err
	}
	return o.commit(ctx)
}

// setBotConnected saves whether the SFU has a bot, as of `at`.
func (i *Instance) setBotConnected(
	ctx context.Context,
	o *op,
	row *repository.ChatsCall,
	bot types.IDV7,
	connected bool,
	at int64,
) error {
	changed, err := o.q.SetChatCallBotConnected(ctx, &repository.SetChatCallBotConnectedParams{
		Connected: connected, StateAt: at, Workspace: row.Workspace, ID: bot,
	})
	if db.IsErrNotFound(err) {
		return nil
	}
	if err != nil {
		i.logger.Warn("failed to save whether a bot is connected", zap.Error(err))
		return db.Error(err)
	}
	if !changed {
		return nil
	}
	return i.announceBots(ctx, o, row, callcontrol.BotChanged{Bot: bot, Notify: callcontrol.NotifyRoom})
}

// inviteBot invites a bot to a call going on, by `by`, whose rights were
// checked; nil when who invites is gone.
func (i *Instance) inviteBot(
	ctx context.Context,
	o *op,
	row *repository.ChatsCall,
	c *Chat,
	params InviteBotParams,
	by *Actor,
) (BotInvitation, error) {
	switch {
	case row.EndedAt.Valid:
		return BotInvitation{}, ErrCallEnded
	case !takesBots(row, c):
		return BotInvitation{}, ErrBotNotAllowedInCall
	}
	present, err := i.presentBots(ctx, o.q, row.Workspace, []types.IDV7{row.ID})
	if err != nil {
		return BotInvitation{}, err
	}
	if len(present) > 0 {
		return BotInvitation{}, ErrBotAlreadyInCall
	}
	in, err := i.callBots.CallBot(ctx, row.Workspace, params.Bot, o.tx)
	if errors.Is(err, integrations.ErrCannotJoinCalls) {
		return BotInvitation{}, ErrBotCannotJoinCalls
	}
	if err != nil {
		return BotInvitation{}, fmt.Errorf("failed to read the integration of a bot: %w", err)
	}
	if err = i.requireBotsNode(ctx, row.Node); err != nil {
		return BotInvitation{}, err
	}
	project, hidden, err := i.projectForBot(ctx, o, row.Workspace, params, by)
	if err != nil {
		return BotInvitation{}, err
	}
	insert := &repository.InsertChatCallBotParams{
		Workspace: row.Workspace, CallID: row.ID, UserID: params.Bot, Integration: in.ID, Project: project,
		ExpiresAt: time.Now().Add(BotInvitationTTL),
	}
	if by != nil {
		insert.InvitedBy = types.NewNullIDV7FromIDV7(&by.User)
	}
	bot, err := o.q.InsertChatCallBot(ctx, insert)
	if err != nil {
		i.logger.Warn("failed to invite a bot to a call", zap.Error(err))
		return BotInvitation{}, db.Error(err)
	}
	calls, err := i.withParticipants(ctx, o.q, row.Workspace, []*repository.ChatsCall{row})
	if err != nil {
		return BotInvitation{}, err
	}
	if err = i.tellBots(ctx, o, calls[0], callcontrol.BotChanged{
		Bot: bot.ID, Notify: callcontrol.NotifyRoom,
	}); err != nil {
		return BotInvitation{}, err
	}
	about, err := i.botCall(ctx, o.q, calls[0], bot, false)
	if err != nil {
		return BotInvitation{}, err
	}
	if err = i.tellIntegration(ctx, o, bot, integrationevents.CallInvited, idPTR(bot.InvitedBy), about); err != nil {
		return BotInvitation{}, err
	}
	return BotInvitation{Call: calls[0], Bot: calls[0].Bots[0], ProjectHidden: hidden}, nil
}

// endedBots tells the bots still in a call that it ended, or invited to it,
// and returns those that took part in it at any time.
func (i *Instance) endedBots(ctx context.Context, o *op, call *Call) ([]types.IDV7, error) {
	if call.Ring {
		return nil, nil
	}
	rows, err := o.q.SelectChatCallBots(ctx, &repository.SelectChatCallBotsParams{
		Workspace: call.Workspace, CallID: call.ID,
	})
	if err != nil {
		i.logger.Warn("failed to list the bots of a call", zap.Error(err))
		return nil, db.Error(err)
	}
	var took []types.IDV7
	for _, bot := range rows {
		if bot.JoinedAt.Valid && !slices.Contains(took, bot.User) {
			took = append(took, bot.User)
		}
		if bot.LeftReason.ChatCallBotLeft != repository.ChatCallBotLeftCallEnded {
			continue
		}
		ended := BotCallEnded{Bot: bot.ID, Call: call.ID, Reason: call.EndReason}
		if call.EndedAt != nil {
			ended.Duration = int64(call.EndedAt.Sub(call.StartedAt).Seconds())
		}
		if err = i.tellIntegration(ctx, o, bot, integrationevents.CallEnded, call.EndedBy, ended); err != nil {
			return nil, err
		}
	}
	return took, nil
}

// inviteAttendees invites the bot among the attendees of an event to its
// call that starts, on behalf of who created the event, unless it was
// removed from the call of this occurrence before. A bot that cannot come
// does not keep the call from starting.
func (i *Instance) inviteAttendees(ctx context.Context, o *op, row *repository.ChatsCall, call Call) (Call, error) {
	bots, err := o.q.SelectEventBots(ctx, &repository.SelectEventBotsParams{
		Workspace: row.Workspace, Event: row.Event.IDV7,
	})
	if err != nil {
		i.logger.Warn("failed to list the bots of an event", zap.Error(err))
		return call, db.Error(err)
	}
	if len(bots) == 0 {
		return call, nil
	}
	event, err := o.q.SelectEventForCall(ctx, &repository.SelectEventForCallParams{
		Occurrence: row.Occurrence, Workspace: row.Workspace, Event: row.Event.IDV7,
	})
	if err != nil {
		i.logger.Warn("failed to read the event of a call", zap.Error(err))
		return call, db.Error(err)
	}
	var by *Actor
	if event.CreatedBy.Valid {
		by = &Actor{User: event.CreatedBy.IDV7}
	}
	for _, bot := range bots {
		last, lastErr := o.q.SelectLastEventBotPresence(ctx, &repository.SelectLastEventBotPresenceParams{
			Workspace: row.Workspace, Event: row.Event.IDV7, Occurrence: row.Occurrence, UserID: bot,
		})
		if lastErr != nil && !db.IsErrNotFound(lastErr) {
			i.logger.Warn("failed to read the last presence of a bot", zap.Error(lastErr))
			return call, db.Error(lastErr)
		}
		if lastErr == nil && last.LeftReason.ChatCallBotLeft == repository.ChatCallBotLeftRemoved {
			continue
		}
		invited, inviteErr := i.inviteBot(ctx, o, row, nil, InviteBotParams{Bot: bot}, by)
		switch {
		case inviteErr == nil:
			return invited.Call, nil
		case errors.Is(inviteErr, ErrBotCannotJoinCalls), errors.Is(inviteErr, ErrNoMediaServer):
			i.logger.Info("the bot of an event could not be invited to its call", zap.Error(inviteErr),
				zap.Stringer("call", row.ID), zap.Stringer("bot", bot))
		default:
			return call, inviteErr
		}
	}
	return call, nil
}

// removeBot takes a bot out of a call, by `by`.
func (i *Instance) removeBot(ctx context.Context, o *op, row *repository.ChatsCall, id, by types.IDV7) error {
	bot, err := i.botOf(ctx, o.q, row.Workspace, id)
	if err != nil {
		return err
	}
	if bot.Call != row.ID {
		return ErrNoSuchBot
	}
	return i.botLeaves(ctx, o, row, bot, repository.ChatCallBotLeftRemoved, &by)
}

// botLeaves makes a bot leave a call going on, or ends its invitation, and
// tells the call, its SFU and the bot. Nothing to do once it left.
func (i *Instance) botLeaves(
	ctx context.Context,
	o *op,
	row *repository.ChatsCall,
	bot *repository.ChatsCallsBot,
	reason repository.ChatCallBotLeft,
	by *types.IDV7,
) error {
	if row.EndedAt.Valid || bot.LeftAt.Valid {
		return nil
	}
	left, err := o.q.LeaveChatCallBot(ctx, &repository.LeaveChatCallBotParams{
		Reason: reason, Workspace: bot.Workspace, ID: bot.ID,
	})
	if err != nil {
		i.logger.Warn("failed to take a bot out of a call", zap.Error(err))
		return db.Error(err)
	}
	if left == 0 {
		return nil
	}
	calls, err := i.withParticipants(ctx, o.q, row.Workspace, []*repository.ChatsCall{row})
	if err != nil {
		return err
	}
	calls[0].BotLeft = &CallBotLeft{ID: bot.ID, User: bot.User, Reason: reason}
	if err = i.tellBots(ctx, o, calls[0], callcontrol.BotChanged{
		Bot: bot.ID, Left: string(reason), Notify: callcontrol.NotifyRoom,
	}); err != nil {
		return err
	}
	if reason == repository.ChatCallBotLeftLeft {
		return nil
	}
	return i.tellIntegration(ctx, o, bot, integrationevents.CallBotRemoved, by,
		BotRemoved{Bot: bot.ID, Call: bot.Call, Reason: reason})
}

// botJoins saves that a bot joins a call for the first time, with what it
// says to the people in it.
func (i *Instance) botJoins(
	ctx context.Context,
	o *op,
	bot *repository.ChatsCallsBot,
	p JoinBotParams,
) (*repository.ChatsCallsBot, error) {
	reason, privacy, err := botTexts(p)
	if err != nil {
		return nil, err
	}
	params := &repository.JoinChatCallBotParams{Workspace: bot.Workspace, ID: bot.ID}
	if params.Reasons, err = json.Marshal(reason); err != nil {
		return nil, fmt.Errorf("failed to encode why a bot joins: %w", err)
	}
	if params.PrivacyUrls, err = json.Marshal(privacy); err != nil {
		return nil, fmt.Errorf("failed to encode the privacy links of a bot: %w", err)
	}
	joined, err := o.q.JoinChatCallBot(ctx, params)
	if err != nil {
		i.logger.Warn("failed to let a bot in a call", zap.Error(err))
		return nil, db.Error(err)
	}
	return joined, nil
}

// projectForBot is the project a bot is invited about, none when it does not
// see it, and whether that is so.
func (i *Instance) projectForBot(
	ctx context.Context,
	o *op,
	workspace types.IDV7,
	params InviteBotParams,
	by *Actor,
) (types.NullIDV7, bool, error) {
	if params.Project == nil || by == nil {
		return types.NullIDV7{}, false, nil
	}
	if _, err := i.visibleProject(ctx, workspace, *params.Project, *by); err != nil {
		return types.NullIDV7{}, false, err
	}
	_, err := o.q.SelectProjectForCall(ctx, &repository.SelectProjectForCallParams{
		Project: *params.Project, Workspace: workspace, Bot: params.Bot,
	})
	if db.IsErrNotFound(err) {
		return types.NullIDV7{}, true, nil
	}
	if err != nil {
		i.logger.Warn("failed to check a bot sees a project", zap.Error(err))
		return types.NullIDV7{}, false, db.Error(err)
	}
	return types.NewNullIDV7FromIDV7(params.Project), false, nil
}

// requireBotsNode refuses bots in a call whose SFU does not know them:
// [ErrNoMediaServer].
func (i *Instance) requireBotsNode(ctx context.Context, node types.NullIDV7) error {
	if !node.Valid {
		return ErrNoMediaServer
	}
	ok, err := i.callNodes.TakesBots(ctx, node.IDV7)
	if err != nil {
		return fmt.Errorf("failed to check the SFU of a call takes bots: %w", err)
	}
	if !ok {
		return ErrNoMediaServer
	}
	return nil
}

// setBotRights tells a call what its reader may do with its bot. When the
// SFU of the call cannot be read, they may not invite one.
func (i *Instance) setBotRights(ctx context.Context, call *Call, c *Chat, reader types.IDV7, creator bool) {
	starter := call.StartedBy != nil && *call.StartedBy == reader
	if call.EndedAt != nil || !starter && !creator {
		return
	}
	if len(call.Bots) > 0 {
		call.CanRemoveBot = true
		return
	}
	if c == nil && call.Event == nil || c != nil && !chatTakesBots(c) {
		return
	}
	call.CanInviteBot = i.requireBotsNode(ctx, call.node) == nil
}

// beginAsBot starts a change of a call by a bot invited to it or in it, or
// that was: the call locked as [Instance.beginOnGuestCall] does. The caller
// rolls the returned operation back.
func (i *Instance) beginAsBot(
	ctx context.Context,
	workspace, id, user types.IDV7,
) (*op, *Chat, *repository.ChatsCall, *repository.ChatsCallsBot, error) {
	bot, err := i.botOf(ctx, i.db.Write().GetRepository(), workspace, id)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if bot.User != user {
		return nil, nil, nil, nil, ErrNoSuchBot
	}
	o, c, row, err := i.beginOnGuestCall(ctx, workspace, bot.Call, nil)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	// Again, as the call is locked now.
	if bot, err = i.botOf(ctx, o.q, workspace, id); err != nil {
		o.rollback(ctx)
		return nil, nil, nil, nil, err
	}
	return o, c, row, bot, nil
}

// botOf reads a presence of a bot in a call.
func (i *Instance) botOf(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, id types.IDV7,
) (*repository.ChatsCallsBot, error) {
	row, err := q.SelectChatCallBot(ctx, &repository.SelectChatCallBotParams{Workspace: workspace, ID: id})
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchBot
	}
	if err != nil {
		i.logger.Warn("failed to read a bot of a call", zap.Error(err))
		return nil, db.Error(err)
	}
	return &row.ChatsCallsBot, nil
}

// presentBots reads the bots invited to calls or in them, by call.
func (i *Instance) presentBots(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	calls []types.IDV7,
) (map[types.IDV7][]CallBot, error) {
	if len(calls) == 0 {
		return map[types.IDV7][]CallBot{}, nil
	}
	rows, err := q.SelectPresentChatCallsBots(ctx, &repository.SelectPresentChatCallsBotsParams{
		Workspace: workspace, Calls: calls,
	})
	if err != nil {
		i.logger.Warn("failed to list the bots of calls", zap.Error(err))
		return nil, db.Error(err)
	}
	inviters := make([]types.IDV7, 0, len(rows))
	for _, r := range rows {
		if r.ChatsCallsBot.InvitedBy.Valid {
			inviters = append(inviters, r.ChatsCallsBot.InvitedBy.IDV7)
		}
	}
	names := i.memberNames(ctx, workspace, inviters)
	out := map[types.IDV7][]CallBot{}
	for _, r := range rows {
		b := r.ChatsCallsBot
		bot := CallBot{
			ID: b.ID, User: b.User, Integration: b.Integration, Name: r.Name,
			LogoURL: i.callBots.LogoURL(b.Integration, db.ToString(r.LogoHash)), State: botState(&b),
			InvitedAt: b.InvitedAt, JoinedAt: db.ToTimePTR(b.JoinedAt),
		}
		if bot.State == CallBotInvited {
			bot.ExpiresAt = &b.ExpiresAt
		}
		if b.InvitedBy.Valid {
			bot.InvitedBy = &CallBotInviter{User: b.InvitedBy.IDV7, Name: names[b.InvitedBy.IDV7]}
		}
		out[b.Call] = append(out[b.Call], bot)
	}
	return out, nil
}

// announceBots reads a call again, and tells it changed for its bots.
func (i *Instance) announceBots(
	ctx context.Context,
	o *op,
	row *repository.ChatsCall,
	change callcontrol.BotChanged,
) error {
	calls, err := i.withParticipants(ctx, o.q, row.Workspace, []*repository.ChatsCall{row})
	if err != nil {
		return err
	}
	return i.tellBots(ctx, o, calls[0], change)
}

// tellBots tells the members that the bots of a call changed, and the SFU
// what did.
func (i *Instance) tellBots(ctx context.Context, o *op, call Call, change callcontrol.BotChanged) error {
	if err := i.tellCall(ctx, o, call, EventCallUpdated); err != nil {
		return err
	}
	return i.tellBotsNode(ctx, o, call.Workspace, call.ID, change)
}

// tellBotsNode tells the SFU of a call what changed for a bot.
func (i *Instance) tellBotsNode(
	ctx context.Context,
	o *op,
	workspace, call types.IDV7,
	change callcontrol.BotChanged,
) error {
	change.Call = call
	return i.publishCall(ctx, o, broker.ChannelChat, messages.NewCallBotChanged(workspace, change), workspace)
}

// tellIntegration tells a bot about its call.
func (i *Instance) tellIntegration(
	ctx context.Context,
	o *op,
	bot *repository.ChatsCallsBot,
	event string,
	by *types.IDV7,
	data any,
) error {
	return i.integrations.Publish(ctx, o.tx, integrationevents.Change{
		Workspace: bot.Workspace, Type: event, Actor: by, NoActor: by == nil, Object: bot.Call,
		Users: []types.IDV7{bot.User}, Data: data,
	})
}

// managesBots tells whether a member invites the bot of a call and removes
// it: who started the call, and who created its event.
func managesBots(row *repository.ChatsCall, user types.IDV7, creator bool) bool {
	return creator || row.StartedBy.Valid && row.StartedBy.IDV7 == user
}

// takesBots tells whether a call takes bots: that of an event, of a public
// or closed channel, or of a topic.
func takesBots(row *repository.ChatsCall, c *Chat) bool {
	if c == nil {
		return row.Event.Valid
	}
	return chatTakesBots(c)
}

// chatTakesBots is [takesBots] for a chat's calls.
func chatTakesBots(c *Chat) bool {
	return writable(c) && c.Visibility != repository.ChatVisibilityPrivate &&
		(c.Kind == repository.ChatKindChannel || c.Kind == repository.ChatKindTopic)
}

func botState(b *repository.ChatsCallsBot) CallBotState {
	switch {
	case !b.JoinedAt.Valid:
		return CallBotInvited
	case b.Connected:
		return CallBotListening
	default:
		return CallBotDisconnected
	}
}

// botTexts checks what a bot says when it joins a call.
func botTexts(p JoinBotParams) (integrations.LocalizedText, integrations.LocalizedText, error) {
	reason, problems := p.Reason.Checked("reason", MaxBotReasonLength)
	privacy, more := p.PrivacyURL.Checked("privacy_url", maxBotLinkLength)
	problems = append(problems, more...)
	for _, locale := range slices.Sorted(maps.Keys(privacy)) {
		u, err := url.Parse(privacy[locale])
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			problems = append(problems, fmt.Sprintf("privacy_url.%s: an https:// address is required", locale))
		}
	}
	if len(problems) > 0 {
		return nil, nil, &InvalidBotTextsError{Problems: problems}
	}
	return reason, privacy, nil
}

// sameTexts refuses other texts than those a bot joined with; none are the
// same ones.
func sameTexts(bot *repository.ChatsCallsBot, p JoinBotParams) error {
	if len(p.Reason) == 0 && len(p.PrivacyURL) == 0 {
		return nil
	}
	reason, privacy, err := botTexts(p)
	if err != nil {
		return err
	}
	said, err := textsOf(bot)
	if err != nil {
		return err
	}
	if !maps.Equal(reason, said.reason) || !maps.Equal(privacy, said.privacy) {
		return ErrBotTextsChanged
	}
	return nil
}

// saidTexts is what a bot said when it joined.
type saidTexts struct {
	reason, privacy integrations.LocalizedText
}

func textsOf(bot *repository.ChatsCallsBot) (saidTexts, error) {
	var out saidTexts
	if err := json.Unmarshal(bot.Reasons, &out.reason); err != nil {
		return saidTexts{}, fmt.Errorf("failed to decode why a bot joined: %w", err)
	}
	if err := json.Unmarshal(bot.PrivacyUrls, &out.privacy); err != nil {
		return saidTexts{}, fmt.Errorf("failed to decode the privacy links of a bot: %w", err)
	}
	return out, nil
}

// asTxs is a transaction as the optional one of a method; none for nil.
func asTxs(tx pgx.Tx) []pgx.Tx {
	if tx == nil {
		return nil
	}
	return []pgx.Tx{tx}
}
