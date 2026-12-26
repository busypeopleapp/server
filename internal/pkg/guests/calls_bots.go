package guests

import (
	"context"
	"errors"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// CallConsents returns what a guest answered to the bots of the call they
// are in, by their link, and whom these hear, the texts in `locale`:
// [chats.ErrNotInCall] when they are in none.
func (i *Instance) CallConsents(
	ctx context.Context,
	token, session string,
	locale repository.Locale,
) ([]chats.CallConsent, error) {
	var out []chats.CallConsent
	err := i.inCall(ctx, token, session, locale, func(workspace, call types.IDV7, reader chats.CallReader) error {
		var err error
		out, err = i.chats.GuestCallConsents(ctx, workspace, call, reader)
		return err
	})
	return out, err
}

// AnswerCallBot records whether a guest lets a bot of the call they are in
// get their audio: see [chats.Instance.AnswerCallBot].
func (i *Instance) AnswerCallBot(
	ctx context.Context,
	token, session string,
	bot types.IDV7,
	answer repository.ChatCallBotAnswer,
	locale repository.Locale,
) (chats.CallConsent, error) {
	var out chats.CallConsent
	err := i.inCall(ctx, token, session, locale, func(workspace, call types.IDV7, reader chats.CallReader) error {
		var err error
		out, err = i.chats.AnswerGuestCallBot(ctx, workspace, call, bot, answer, reader)
		return err
	})
	return out, err
}

// inCall runs `do` on the call of a link the guest is in. The link of a
// series may have several calls going on: the first that knows the guest,
// and the bot they answer, is theirs.
func (i *Instance) inCall(
	ctx context.Context,
	token, session string,
	locale repository.Locale,
	do func(workspace, call types.IDV7, reader chats.CallReader) error,
) error {
	link, _, err := i.authenticate(ctx, KindCall, token, session)
	if err != nil {
		return err
	}
	calls := []types.IDV7{}
	if link.Invitation.Event == nil {
		calls = append(calls, *link.Invitation.Call)
	} else {
		c, eventErr := i.eventCall(ctx, link.Invitation)
		if eventErr != nil {
			return eventErr
		}
		calls = append(calls, c.Ongoing...)
	}
	reader := chats.CallReader{User: link.Guest, Guest: true, Locale: locale}
	failed := ErrCallEnded
	for _, id := range calls {
		err = callErr(do(link.Workspace.ID(), id, reader))
		switch {
		case errors.Is(err, chats.ErrBotGone):
			failed = err
		case errors.Is(err, chats.ErrNotInCall):
			if !errors.Is(failed, chats.ErrBotGone) {
				failed = err
			}
		case !errors.Is(err, ErrCallEnded):
			return err
		}
	}
	return failed
}
