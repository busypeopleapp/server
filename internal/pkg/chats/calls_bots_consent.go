package chats

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNotInCall is returned to someone who reads who a bot hears, or
	// accepts it, without a device in the call.
	ErrNotInCall = errors.New("not in the call")
	// ErrInvalidBotAnswer is returned for an answer other than accepted and
	// refused.
	ErrInvalidBotAnswer = errors.New("invalid answer to a bot")
)

// CallConsent is whether someone in a call lets a bot get their audio, and
// what they decide on.
type CallConsent struct {
	Bot types.IDV7
	// Reason is why the bot joined, and PrivacyURL the link to its privacy
	// terms, each in the reader's language, else in English.
	Reason        string
	ReasonLocale  repository.Locale
	PrivacyURL    string
	PrivacyLocale repository.Locale
	// Answer is the reader's own; nil before they answer.
	Answer *repository.ChatCallBotAnswer
	// AnswerNumber numbers their answers to the bot; 0 before any.
	AnswerNumber int64
	AnsweredAt   *time.Time
	// Heard are the people in the call now whose audio the bot gets. The
	// others are not told apart: they refused, or did not answer.
	Heard []HeardPerson
}

// HeardPerson is someone whose audio a bot gets.
type HeardPerson struct {
	User types.IDV7
	// External tells a guest, from outside the workspace.
	External bool
}

// CallReader is who reads the consents of a call or answers: a member, or a
// guest.
type CallReader struct {
	User   types.IDV7
	Guest  bool
	Locale repository.Locale
}

// BotConsentChanged tells a bot what someone answered.
type BotConsentChanged struct {
	Bot    types.IDV7                   `json:"id"`
	Call   types.IDV7                   `json:"call"`
	User   types.IDV7                   `json:"user"`
	Name   string                       `json:"name"`
	Extern bool                         `json:"external"`
	Answer repository.ChatCallBotAnswer `json:"answer"`
}

// callPerson is someone in a call: a member, or a guest.
type callPerson struct {
	user  types.IDV7
	guest bool
}

// botAnswers are the last answers of people to bots, by bot.
type botAnswers map[types.IDV7]map[callPerson]*repository.ChatsCallsBotsAnswer

// CallConsents returns what the reader answered to the bots that joined a
// call of a chat, and whom these hear, read on the primary. The reader must
// be in the call ([ErrNotInCall]); [ErrCallEnded] once it ended.
func (i *Instance) CallConsents(
	ctx context.Context,
	workspace, chat, id types.IDV7,
	reader CallReader,
) ([]CallConsent, error) {
	out, err := i.consents(ctx, workspace, id, reader, func(row *repository.ChatsCall) bool {
		return row.Chat.Valid && row.Chat.IDV7 == chat
	})
	return out, i.hideCall(ctx, workspace, chat, reader, err)
}

// EventCallConsents is [Instance.CallConsents] for the call going on of an
// event.
func (i *Instance) EventCallConsents(ctx context.Context, t EventTarget, reader CallReader) ([]CallConsent, error) {
	id, err := i.ongoingEventCall(ctx, t)
	if err != nil {
		return nil, err
	}
	return i.consents(ctx, t.Workspace, id, reader, func(*repository.ChatsCall) bool { return true })
}

// GuestCallConsents is [Instance.CallConsents] for a guest of a call.
func (i *Instance) GuestCallConsents(
	ctx context.Context,
	workspace, id types.IDV7,
	reader CallReader,
) ([]CallConsent, error) {
	return i.consents(ctx, workspace, id, reader, func(*repository.ChatsCall) bool { return true })
}

// AnswerCallBot records whether the reader lets a bot of a call of a chat
// get their audio, on all their devices, and has the SFU apply it. Accepting
// takes a device in the call ([ErrNotInCall]); who took part in it may
// refuse until it ends. The same answer again changes nothing. [ErrBotGone]
// for a bot that left, [ErrCallEnded] once the call ended.
func (i *Instance) AnswerCallBot(
	ctx context.Context,
	workspace, chat, id, bot types.IDV7,
	answer repository.ChatCallBotAnswer,
	reader CallReader,
) (CallConsent, error) {
	out, err := i.answer(ctx, workspace, id, bot, answer, reader, func(row *repository.ChatsCall) bool {
		return row.Chat.Valid && row.Chat.IDV7 == chat
	})
	return out, i.hideCall(ctx, workspace, chat, reader, err)
}

// AnswerEventCallBot is [Instance.AnswerCallBot] for the call going on of an
// event.
func (i *Instance) AnswerEventCallBot(
	ctx context.Context,
	t EventTarget,
	bot types.IDV7,
	answer repository.ChatCallBotAnswer,
	reader CallReader,
) (CallConsent, error) {
	id, err := i.ongoingEventCall(ctx, t)
	if err != nil {
		return CallConsent{}, err
	}
	return i.answer(ctx, t.Workspace, id, bot, answer, reader, func(*repository.ChatsCall) bool { return true })
}

// AnswerGuestCallBot is [Instance.AnswerCallBot] for a guest of a call.
func (i *Instance) AnswerGuestCallBot(
	ctx context.Context,
	workspace, id, bot types.IDV7,
	answer repository.ChatCallBotAnswer,
	reader CallReader,
) (CallConsent, error) {
	return i.answer(ctx, workspace, id, bot, answer, reader, func(*repository.ChatsCall) bool { return true })
}

// HandleCallAudioRefused records that someone refused a bot their audio with
// the SFU, unless they gave a later answer meanwhile. Only database errors
// retry.
func (i *Instance) HandleCallAudioRefused(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.CallAudioRefused](env)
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
	who := callPerson{msg.UserID, msg.Guest}
	call, bot, err := i.answerable(ctx, o, row, msg.BotID, who)
	if errors.Is(err, ErrBotGone) || errors.Is(err, ErrNotInCall) {
		return nil
	}
	if err != nil {
		return err
	}
	answers, err := i.answersTo(ctx, o.q, row.Workspace, []types.IDV7{bot.ID})
	if err != nil {
		return err
	}
	last := answers[bot.ID][who]
	if last != nil && (last.Number > msg.Number || last.Answer == repository.ChatCallBotAnswerRefused) {
		return nil
	}
	shown := CallReader{User: who.user, Guest: who.guest, Locale: repository.LocaleEnUS}
	if last != nil {
		shown.Locale = repository.Locale(last.ReasonLocale)
	}
	if _, err = i.recordAnswer(ctx, o, call, bot, shown, last, msg.Number,
		repository.ChatCallBotAnswerRefused); err != nil {
		return err
	}
	return o.commit(ctx)
}

// hideCall keeps an error about a call from someone who may not read its
// chat, once they are known not to be in it.
func (i *Instance) hideCall(ctx context.Context, workspace, chat types.IDV7, reader CallReader, err error) error {
	if !errors.Is(err, ErrNotInCall) && !errors.Is(err, ErrCallEnded) {
		return err
	}
	if _, readErr := i.requireReader(ctx, workspace, chat, Actor{User: reader.User}); readErr != nil {
		return readErr
	}
	return err
}

// consents reads the consents of a call that is one of the reader's.
func (i *Instance) consents(
	ctx context.Context,
	workspace, id types.IDV7,
	reader CallReader,
	ours func(*repository.ChatsCall) bool,
) ([]CallConsent, error) {
	q := i.db.Write().GetRepository()
	row, err := q.SelectChatCall(ctx, &repository.SelectChatCallParams{Workspace: workspace, ID: id})
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchCall
	}
	if err != nil {
		i.logger.Warn("failed to read a call", zap.Error(err))
		return nil, db.Error(err)
	}
	if !ours(row) {
		return nil, ErrNoSuchCall
	}
	calls, err := i.withParticipants(ctx, q, workspace, []*repository.ChatsCall{row})
	if err != nil {
		return nil, err
	}
	call := calls[0]
	if _, in := call.has(callPerson{reader.User, reader.Guest}); !in && call.EndedAt == nil {
		return nil, ErrNotInCall
	}
	if call.EndedAt != nil {
		return nil, ErrCallEnded
	}
	ids := []types.IDV7{}
	for _, b := range call.Bots {
		if b.State != CallBotInvited {
			ids = append(ids, b.ID)
		}
	}
	answers, err := i.answersTo(ctx, q, workspace, ids)
	if err != nil {
		return nil, err
	}
	out := make([]CallConsent, 0, len(ids))
	for _, b := range ids {
		bot, readErr := i.botOf(ctx, q, workspace, b)
		if readErr != nil {
			return nil, readErr
		}
		consent, readErr := consentTo(call, bot, reader, answers)
		if readErr != nil {
			return nil, readErr
		}
		out = append(out, consent)
	}
	return out, nil
}

// answer records an answer of the reader, to a bot of a call that is one of
// theirs.
func (i *Instance) answer(
	ctx context.Context,
	workspace, id, bot types.IDV7,
	answer repository.ChatCallBotAnswer,
	reader CallReader,
	ours func(*repository.ChatsCall) bool,
) (CallConsent, error) {
	if !answer.Valid() {
		return CallConsent{}, ErrInvalidBotAnswer
	}
	o, _, row, err := i.beginOnGuestCall(ctx, workspace, id, nil)
	if err != nil {
		return CallConsent{}, err
	}
	defer o.rollback(ctx)
	if !ours(row) {
		return CallConsent{}, ErrNoSuchCall
	}
	if row.EndedAt.Valid {
		return CallConsent{}, ErrCallEnded
	}
	who := callPerson{reader.User, reader.Guest}
	call, b, err := i.answerable(ctx, o, row, bot, who)
	if err != nil {
		return CallConsent{}, err
	}
	if _, in := call.has(who); !in && answer == repository.ChatCallBotAnswerAccepted {
		return CallConsent{}, ErrNotInCall
	}
	answers, err := i.answersTo(ctx, o.q, workspace, []types.IDV7{b.ID})
	if err != nil {
		return CallConsent{}, err
	}
	last := answers[b.ID][who]
	if last == nil || last.Answer != answer {
		var after int64
		if last != nil {
			after = last.Number
		}
		if answers[b.ID][who], err = i.recordAnswer(ctx, o, call, b, reader, last, after, answer); err != nil {
			return CallConsent{}, err
		}
		if err = o.commit(ctx); err != nil {
			return CallConsent{}, err
		}
	}
	return consentTo(call, b, reader, answers)
}

// answerable loads a bot that asks for the audio of someone who takes part
// in a call going on, or did: [ErrBotGone] for a bot that has not joined, or
// left, [ErrNotInCall] for anyone else.
func (i *Instance) answerable(
	ctx context.Context,
	o *op,
	row *repository.ChatsCall,
	id types.IDV7,
	who callPerson,
) (Call, *repository.ChatsCallsBot, error) {
	calls, err := i.withParticipants(ctx, o.q, row.Workspace, []*repository.ChatsCall{row})
	if err != nil {
		return Call{}, nil, err
	}
	if took, _ := calls[0].has(who); !took {
		return Call{}, nil, ErrNotInCall
	}
	bot, err := i.botOf(ctx, o.q, row.Workspace, id)
	if errors.Is(err, ErrNoSuchBot) {
		return Call{}, nil, ErrBotGone
	}
	if err != nil {
		return Call{}, nil, err
	}
	if bot.Call != row.ID || bot.LeftAt.Valid || !bot.JoinedAt.Valid {
		return Call{}, nil, ErrBotGone
	}
	return calls[0], bot, nil
}

// recordAnswer saves an answer to a bot, numbered after `after` and the last
// one, and tells the SFU and the bot. Everyone in the call is told to read
// again when that changes whom the bot hears; only their own devices
// otherwise, so that nobody learns who refused.
func (i *Instance) recordAnswer(
	ctx context.Context,
	o *op,
	call Call,
	bot *repository.ChatsCallsBot,
	reader CallReader,
	last *repository.ChatsCallsBotsAnswer,
	after int64,
	answer repository.ChatCallBotAnswer,
) (*repository.ChatsCallsBotsAnswer, error) {
	said, err := textsOf(bot)
	if err != nil {
		return nil, err
	}
	_, reasonLocale := said.reason.Shown(reader.Locale)
	_, privacyLocale := said.privacy.Shown(reader.Locale)
	params := &repository.InsertChatCallBotAnswerParams{
		Workspace: bot.Workspace, Bot: bot.ID, Number: after + 1, Answer: answer,
		ReasonLocale: string(reasonLocale), PrivacyLocale: string(privacyLocale),
	}
	if reader.Guest {
		params.Guest = types.NewNullIDV7FromIDV7(&reader.User)
	} else {
		params.UserID = types.NewNullIDV7FromIDV7(&reader.User)
	}
	row, err := o.q.InsertChatCallBotAnswer(ctx, params)
	if err != nil {
		i.logger.Warn("failed to save an answer to a bot", zap.Error(err))
		return nil, db.Error(err)
	}
	accepted := answer == repository.ChatCallBotAnswerAccepted
	before := last != nil && last.Answer == repository.ChatCallBotAnswerAccepted
	who := callPerson{reader.User, reader.Guest}
	notify := callcontrol.NotifyPerson
	if _, in := call.has(who); in && accepted != before {
		notify = callcontrol.NotifyRoom
	}
	if err = i.tellBotsNode(ctx, o, call.Workspace, call.ID, callcontrol.BotChanged{
		Bot: bot.ID, Notify: notify,
		Answers: []callcontrol.BotAnswer{
			{User: reader.User, Guest: reader.Guest, Number: row.Number, Accepted: accepted},
		},
	}); err != nil {
		return nil, err
	}
	by := &reader.User
	if reader.Guest {
		by = nil
	}
	return row, i.tellIntegration(ctx, o, bot, integrationevents.CallConsentChanged, by, BotConsentChanged{
		Bot: bot.ID, Call: call.ID, User: reader.User, Name: i.personName(ctx, call, who), Extern: reader.Guest,
		Answer: answer,
	})
}

// tellHeard has everyone in a call read again whom its bots hear, as someone
// a bot hears came in on their first device, or left on their last.
func (i *Instance) tellHeard(ctx context.Context, o *op, call Call, who callPerson, joined bool) error {
	devices := 0
	for _, p := range call.Participants {
		if p.User == who.user && p.External == who.guest && p.LeftAt == nil {
			devices++
		}
	}
	if joined && devices != 1 || !joined && devices != 0 {
		return nil
	}
	ids := make([]types.IDV7, 0, len(call.Bots))
	for _, b := range call.Bots {
		ids = append(ids, b.ID)
	}
	answers, err := i.answersTo(ctx, o.q, call.Workspace, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if a := answers[id][who]; a == nil || a.Answer != repository.ChatCallBotAnswerAccepted {
			continue
		}
		if err = i.tellBotsNode(ctx, o, call.Workspace, call.ID, callcontrol.BotChanged{
			Bot: id, Notify: callcontrol.NotifyRoom,
		}); err != nil {
			return err
		}
	}
	return nil
}

// ongoingEventCall finds the call going on of an event, on the primary:
// [ErrCallEnded] without one.
func (i *Instance) ongoingEventCall(ctx context.Context, t EventTarget) (types.IDV7, error) {
	calls, err := i.db.Write().GetRepository().SelectOngoingEventCalls(ctx,
		&repository.SelectOngoingEventCallsParams{Workspace: t.Workspace, Event: t.Event})
	if err != nil {
		i.logger.Warn("failed to list the calls of an event", zap.Error(err))
		return types.IDV7{}, db.Error(err)
	}
	at := slices.IndexFunc(calls, func(c *repository.ChatsCall) bool {
		if t.Occurrence == nil {
			return !c.Occurrence.Valid
		}
		return c.Occurrence.Valid && c.Occurrence.Time.Equal(*t.Occurrence)
	})
	if at < 0 {
		return types.IDV7{}, ErrCallEnded
	}
	return calls[at].ID, nil
}

// answersTo reads the last answer of each person to bots.
func (i *Instance) answersTo(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	bots []types.IDV7,
) (botAnswers, error) {
	out := botAnswers{}
	for _, b := range bots {
		out[b] = map[callPerson]*repository.ChatsCallsBotsAnswer{}
	}
	if len(bots) == 0 {
		return out, nil
	}
	rows, err := q.SelectChatCallBotAnswers(ctx, &repository.SelectChatCallBotAnswersParams{
		Workspace: workspace, Bots: bots,
	})
	if err != nil {
		i.logger.Warn("failed to list the answers to bots", zap.Error(err))
		return nil, db.Error(err)
	}
	for _, r := range rows {
		who := callPerson{r.User.IDV7, false}
		if r.Guest.Valid {
			who = callPerson{r.Guest.IDV7, true}
		}
		out[r.Bot][who] = r
	}
	return out, nil
}

// personName is the name of someone in a call.
func (i *Instance) personName(ctx context.Context, call Call, who callPerson) string {
	if !who.guest {
		return i.memberNames(ctx, call.Workspace, []types.IDV7{who.user})[who.user]
	}
	for _, p := range call.Participants {
		if p.External && p.User == who.user {
			return p.Name
		}
	}
	return ""
}

// has tells whether someone took part in a call, and is in it now.
func (c *Call) has(who callPerson) (bool, bool) {
	took, in := false, false
	for _, p := range c.Participants {
		if p.User == who.user && p.External == who.guest {
			took, in = true, in || p.LeftAt == nil
		}
	}
	return took, in
}

// consentTo is what the reader answered to a bot, and whom it hears.
func consentTo(
	call Call,
	bot *repository.ChatsCallsBot,
	reader CallReader,
	answers botAnswers,
) (CallConsent, error) {
	said, err := textsOf(bot)
	if err != nil {
		return CallConsent{}, err
	}
	out := CallConsent{Bot: bot.ID, Heard: []HeardPerson{}}
	out.Reason, out.ReasonLocale = said.reason.Shown(reader.Locale)
	out.PrivacyURL, out.PrivacyLocale = said.privacy.Shown(reader.Locale)
	if a := answers[bot.ID][callPerson{reader.User, reader.Guest}]; a != nil {
		out.Answer, out.AnswerNumber, out.AnsweredAt = &a.Answer, a.Number, &a.AnsweredAt
	}
	for _, p := range call.Participants {
		heard := HeardPerson{User: p.User, External: p.External}
		a := answers[bot.ID][callPerson{p.User, p.External}]
		if p.LeftAt != nil || a == nil || a.Answer != repository.ChatCallBotAnswerAccepted ||
			slices.Contains(out.Heard, heard) {
			continue
		}
		out.Heard = append(out.Heard, heard)
	}
	return out, nil
}
