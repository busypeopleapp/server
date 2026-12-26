package calendars

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrTooManyBots is returned when inviting more than one bot that joins
// calls to an event: a call has one at most.
var ErrTooManyBots = errors.New("an event has one bot that joins calls at most")

// InviteBot invites a bot to the call going on of an event: who created the
// event and who started the call can ([chats.ErrNotBotManager]).
// [chats.ErrNoSuchCall] without a call going on.
func (i *Instance) InviteBot(
	ctx context.Context,
	workspace, id types.IDV7,
	occurrence *time.Time,
	params chats.InviteBotParams,
	actor Actor,
) (chats.BotInvitation, error) {
	c, err := i.callable(ctx, workspace, id, occurrence, actor)
	if err != nil {
		return chats.BotInvitation{}, err
	}
	return i.chats.InviteBotToEvent(ctx, c.target, params, chats.Actor{
		User: actor.User, WorkspaceAdmin: actor.WorkspaceAdmin,
	}, c.creator)
}

// RemoveBot removes a bot from the call going on of an event, as who may
// invite it. It is not invited to the call of this occurrence again when
// that starts again.
func (i *Instance) RemoveBot(
	ctx context.Context,
	workspace, id types.IDV7,
	occurrence *time.Time,
	bot types.IDV7,
	actor Actor,
) error {
	c, err := i.callable(ctx, workspace, id, occurrence, actor)
	if err != nil {
		return err
	}
	return i.chats.RemoveBotFromEvent(ctx, c.target, bot, chats.Actor{
		User: actor.User, WorkspaceAdmin: actor.WorkspaceAdmin,
	}, c.creator)
}

// CallConsents returns what the actor answered to the bots of the call going
// on of an event, and whom these hear: see [chats.Instance.CallConsents].
func (i *Instance) CallConsents(
	ctx context.Context,
	workspace, id types.IDV7,
	occurrence *time.Time,
	locale repository.Locale,
	actor Actor,
) ([]chats.CallConsent, error) {
	c, err := i.callable(ctx, workspace, id, occurrence, actor)
	if err != nil {
		return nil, err
	}
	return i.chats.EventCallConsents(ctx, c.target, chats.CallReader{User: actor.User, Locale: locale})
}

// AnswerCallBot records whether the actor lets a bot of the call going on of
// an event get their audio: see [chats.Instance.AnswerCallBot].
func (i *Instance) AnswerCallBot(
	ctx context.Context,
	workspace, id types.IDV7,
	occurrence *time.Time,
	bot types.IDV7,
	answer repository.ChatCallBotAnswer,
	locale repository.Locale,
	actor Actor,
) (chats.CallConsent, error) {
	c, err := i.callable(ctx, workspace, id, occurrence, actor)
	if err != nil {
		return chats.CallConsent{}, err
	}
	return i.chats.AnswerEventCallBot(ctx, c.target, bot, answer, chats.CallReader{User: actor.User, Locale: locale})
}

// withRights tells an access to the call of an event what who gets it may do
// with its bot.
func (i *Instance) withRights(
	ctx context.Context,
	access chats.CallAccess,
	c callable,
	actor Actor,
) chats.CallAccess {
	i.chats.SetEventCallRights(ctx, &access.Call, actor.User, c.creator)
	return access
}

// splitBots tells the people and the bots that join calls apart, among
// members of a workspace. In the transaction of a change if any, which then
// remembers them.
func (i *Instance) splitBots(
	ctx context.Context,
	o *op,
	workspace types.IDV7,
	users []types.IDV7,
) ([]types.IDV7, []types.IDV7, error) {
	known := map[types.IDV7]bool{}
	if o != nil {
		known = o.bots
	}
	unknown := slices.DeleteFunc(slices.Clone(users), func(u types.IDV7) bool {
		_, ok := known[u]
		return ok
	})
	if len(unknown) > 0 {
		var err error
		if known, err = i.readBots(ctx, o, workspace, unknown, known); err != nil {
			return nil, nil, err
		}
	}
	people, bots := make([]types.IDV7, 0, len(users)), []types.IDV7{}
	for _, u := range users {
		if known[u] {
			bots = append(bots, u)
		} else {
			people = append(people, u)
		}
	}
	return people, bots, nil
}

// readBots adds to `known` which of `users` are bots that join calls.
func (i *Instance) readBots(
	ctx context.Context,
	o *op,
	workspace types.IDV7,
	users []types.IDV7,
	known map[types.IDV7]bool,
) (map[types.IDV7]bool, error) {
	var txs []pgx.Tx
	if o != nil {
		txs = append(txs, o.tx)
	}
	bots, err := i.callBots.CallBots(ctx, workspace, users, txs...)
	if err != nil {
		return nil, fmt.Errorf("failed to read which attendees are bots: %w", err)
	}
	for _, u := range users {
		_, known[u] = bots[u]
	}
	return known, nil
}

// acceptForBots answers yes for the bots that join calls among attendees
// just invited to an event, or asked again: nobody is there to answer for
// them.
func (i *Instance) acceptForBots(
	ctx context.Context,
	o *op,
	workspace, event types.IDV7,
	attendees []types.IDV7,
) error {
	_, bots, err := i.splitBots(ctx, o, workspace, attendees)
	if err != nil || len(bots) == 0 {
		return err
	}
	if err = o.q.AcceptEventForBots(ctx, &repository.AcceptEventForBotsParams{
		Workspace: workspace, Event: event, Bots: bots,
	}); err != nil {
		return i.dbErr("answer for the bots invited to an event", err)
	}
	return nil
}
