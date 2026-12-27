package chats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
)

// NotificationBotNotJoined notifies who invited a bot to a call that it did
// not join: it did not answer in time, or refused.
const NotificationBotNotJoined = "call.bot_not_joined"

const (
	// callBotsJob names the single-instance lock of the sweep of the bots.
	callBotsJob = "chats.call_bots"
	// callBotsPeriod is how often it runs.
	callBotsPeriod = 10 * time.Second
	// callBotsBatch bounds a sweep.
	callBotsBatch = 500
	// botReachGrace is how long a bot that joined may take to reach the SFU.
	botReachGrace = time.Minute
)

// botNotJoinedData is the data of a [NotificationBotNotJoined].
type botNotJoinedData struct {
	// Bot is the member it is, and Name its name.
	Bot  types.IDV7 `json:"bot"`
	Name string     `json:"name"`
	Call types.IDV7 `json:"call"`
	// Chat is that of the call; Event and Occurrence instead for the call of
	// an event.
	Chat       *types.IDV7 `json:"chat,omitempty"`
	Event      *types.IDV7 `json:"event,omitempty"`
	Occurrence *time.Time  `json:"occurrence,omitempty"`
	// Refused tells the bot refused, and Reason why, by locale, if it said.
	Refused bool                       `json:"refused,omitempty"`
	Reason  integrations.LocalizedText `json:"reason,omitempty"`
}

// SweepCallBots ends the invitations of the bots that did not join in time,
// whose inviter is notified, takes out the bots whose integration is off,
// and says disconnected those that never reached the SFU; on one instance at
// a time. Returns how many bots changed.
func (i *Instance) SweepCallBots(ctx context.Context, now time.Time) (int, error) {
	changed := 0
	_, err := db.RunExclusive(ctx, i.db, callBotsJob, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := i.db.Write().GetRepository().WithTx(tx).SelectOngoingChatCallsBots(ctx, callBotsBatch)
		if err != nil {
			i.logger.Warn("failed to list the bots in calls", zap.Error(err))
			return db.Error(err)
		}
		users := map[types.IDV7][]types.IDV7{}
		for _, r := range rows {
			users[r.Workspace] = append(users[r.Workspace], r.User)
		}
		able := map[types.IDV7]map[types.IDV7]integrations.Integration{}
		for workspace, list := range users {
			if able[workspace], err = i.callBots.CallBots(ctx, workspace, list, tx); err != nil {
				return fmt.Errorf("failed to read the integrations of the bots in calls: %w", err)
			}
		}
		for _, r := range rows {
			_, on := able[r.Workspace][r.User]
			ok, sweepErr := i.sweepBot(ctx, tx, r, on, now)
			if sweepErr != nil {
				return sweepErr
			}
			if ok {
				changed++
			}
		}
		return nil
	})
	return changed, err
}

// DescribeBotNotJoined reads a [NotificationBotNotJoined] in an email.
func (i *Instance) DescribeBotNotJoined(
	_ context.Context,
	_ pgx.Tx,
	n notifications.Notification,
	_ string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data botNotJoinedData
	if err := json.Unmarshal(n.Data, &data); err != nil || data.Name == "" {
		return notifications.EmailLine{}, false
	}
	text := l.Get("%s did not join the call you invited it to", data.Name)
	if reason := strings.Join(strings.Fields(data.Reason.Resolve(l.Code())), " "); reason != "" {
		text = l.Get("%s refused to join the call you invited it to: %s", data.Name, reason)
	} else if data.Refused {
		text = l.Get("%s refused to join the call you invited it to", data.Name)
	}
	return notifications.EmailLine{Kind: mailing.ItemOther, Text: text, Subject: data.Name}, true
}

// sweepBot settles one bot of a call; true when it changed.
func (i *Instance) sweepBot(
	ctx context.Context,
	tx pgx.Tx,
	bot *repository.ChatsCallsBot,
	able bool,
	now time.Time,
) (bool, error) {
	expired := !bot.JoinedAt.Valid && now.After(bot.ExpiresAt)
	unreached := bot.JoinedAt.Valid && bot.Connected && bot.StateAt == 0 &&
		now.Sub(bot.JoinedAt.Time) > botReachGrace
	if able && !expired && !unreached {
		return false, nil
	}
	o, c, row, err := i.beginOnGuestCall(ctx, bot.Workspace, bot.Call, []pgx.Tx{tx})
	if errors.Is(err, ErrNoSuchCall) || errors.Is(err, ErrNoSuchChat) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Again, as the call is locked now: it may have joined.
	if bot, err = i.botOf(ctx, o.q, bot.Workspace, bot.ID); err != nil {
		return false, err
	}
	switch {
	case bot.LeftAt.Valid || row.EndedAt.Valid:
		return false, nil
	case !able:
		return true, i.botLeaves(ctx, o, row, bot, repository.ChatCallBotLeftIntegrationOff, nil)
	case expired && !bot.JoinedAt.Valid:
		return true, i.expireBot(ctx, o, row, c, bot)
	case unreached && bot.StateAt == 0:
		// Any state the SFU tells next is later.
		return true, i.setBotConnected(ctx, o, row, bot.ID, false, 1)
	default:
		return false, nil
	}
}

// expireBot ends the invitation of a bot that did not join, and notifies who
// invited it.
func (i *Instance) expireBot(
	ctx context.Context,
	o *op,
	row *repository.ChatsCall,
	c *Chat,
	bot *repository.ChatsCallsBot,
) error {
	if err := i.botLeaves(ctx, o, row, bot, repository.ChatCallBotLeftExpired, nil); err != nil {
		return err
	}
	return i.notifyBotNotJoined(ctx, o, row, c, bot, botNotJoinedData{})
}

// notifyBotNotJoined notifies who invited a bot to a call that it did not
// join; data tells whether it refused, and why.
func (i *Instance) notifyBotNotJoined(
	ctx context.Context,
	o *op,
	row *repository.ChatsCall,
	c *Chat,
	bot *repository.ChatsCallsBot,
	data botNotJoinedData,
) error {
	if !bot.InvitedBy.Valid {
		return nil
	}
	shown, err := o.q.SelectChatCallBot(ctx, &repository.SelectChatCallBotParams{Workspace: bot.Workspace, ID: bot.ID})
	if err != nil {
		i.logger.Warn("failed to read a bot of a call", zap.Error(err))
		return db.Error(err)
	}
	data.Bot, data.Name, data.Call = bot.User, shown.Name, row.ID
	if c != nil {
		data.Chat = &c.ID
	} else {
		data.Event, data.Occurrence = idPTR(row.Event), db.ToTimePTR(row.Occurrence)
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("failed to encode a notification: %w", err)
	}
	if _, err = i.notifications.Notify(ctx, o.tx, notifications.NotifyParams{
		Workspace: bot.Workspace, Users: []types.IDV7{bot.InvitedBy.IDV7}, Kind: NotificationBotNotJoined,
		Data: encoded, Key: NotificationBotNotJoined + ":" + bot.ID.String(),
	}); err != nil {
		return fmt.Errorf("failed to notify that a bot did not join: %w", err)
	}
	return nil
}

// removeMemberBots takes a bot that left the workspace, its integration
// being removed, out of the calls there. Nothing to do for a person.
func (i *Instance) removeMemberBots(ctx context.Context, tx pgx.Tx, workspace, user types.IDV7) error {
	q := i.db.Write().GetRepository()
	if tx != nil {
		q = q.WithTx(tx)
	}
	rows, err := q.SelectPresentCallsOfBot(ctx, &repository.SelectPresentCallsOfBotParams{
		Workspace: workspace, UserID: user,
	})
	if err != nil {
		i.logger.Warn("failed to list the calls of a bot", zap.Error(err))
		return db.Error(err)
	}
	for _, r := range rows {
		if err = i.removeMemberBot(ctx, tx, workspace, r.Call, r.ID); err != nil {
			return err
		}
	}
	return nil
}

func (i *Instance) removeMemberBot(ctx context.Context, tx pgx.Tx, workspace, call, id types.IDV7) error {
	o, _, row, err := i.beginOnGuestCall(ctx, workspace, call, asTxs(tx))
	if errors.Is(err, ErrNoSuchCall) || errors.Is(err, ErrNoSuchChat) {
		return nil
	}
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	bot, err := i.botOf(ctx, o.q, workspace, id)
	if err != nil {
		return err
	}
	if err = i.botLeaves(ctx, o, row, bot, repository.ChatCallBotLeftIntegrationOff, nil); err != nil {
		return err
	}
	return o.commit(ctx)
}

func (i *Instance) runCallBotsJob() {
	t := time.NewTicker(callBotsPeriod)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			if n, err := i.SweepCallBots(i.runningCtx, time.Now()); err != nil {
				i.logger.Warn("sweep of the bots in calls failed", zap.Error(err))
			} else if n > 0 {
				i.logger.Info("settled the bots in calls", zap.Int("count", n))
			}
		case <-i.runningCtx.Done():
			return
		}
	}
}
