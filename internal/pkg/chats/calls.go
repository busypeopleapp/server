package chats

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchCall is returned for a call that is not one of the chat's.
	ErrNoSuchCall = errors.New("no such call")
	// ErrCallEnded is returned when joining a call that ended.
	ErrCallEnded = errors.New("call ended")
	// ErrCallFull is returned when a call already has as many people as
	// the workspace allows.
	ErrCallFull = errors.New("call is full")
	// ErrInvalidDevice is returned for a missing or too long device
	// identifier.
	ErrInvalidDevice = errors.New("invalid device")
	// ErrInvalidCallKind is returned for a call kind other than audio or
	// video.
	ErrInvalidCallKind = errors.New("invalid call kind")
)

// Call timing and bounds.
const (
	// CallRingTimeout ends a call nobody answered as missed, but one people
	// were invited to by email, who need more time.
	CallRingTimeout = time.Minute
	// CallMaxDuration ends a call still going after it, as expired: its
	// participants surely left without telling.
	CallMaxDuration = 12 * time.Hour
	// maxDeviceLength bounds a device identifier.
	maxDeviceLength = 64
	// callsJob names the single-instance lock of the call sweep.
	callsJob = "chats.calls"
	// callsPeriod is how often the call sweep runs.
	callsPeriod = 30 * time.Second
	// staleCallsBatch bounds a sweep.
	staleCallsBatch = 100
	// DefaultCallsPage and MaxCallsPage bound the call history pages.
	DefaultCallsPage = 20
	MaxCallsPage     = 100
)

// Call events.
const (
	EventCallStarted  = "call.started"
	EventCallUpdated  = "call.updated"
	EventCallEnded    = "call.ended"
	EventCallDeclined = "call.declined"
)

// CallParticipant is a device of a user in a call, or of a guest from
// outside the workspace.
type CallParticipant struct {
	// User is the member, or the guest when External.
	User types.IDV7 `json:"user"`
	// Name is a guest's; clients know the members'.
	Name     string     `json:"name,omitempty"`
	External bool       `json:"external,omitempty"`
	Device   string     `json:"device"`
	JoinedAt time.Time  `json:"joined_at"`
	LeftAt   *time.Time `json:"left_at,omitempty"`
}

// Call is a call of a chat, or of a calendar event.
type Call struct {
	Workspace types.IDV7 `json:"-"`
	ID        types.IDV7 `json:"id"`
	// Chat is zero for the call of an event.
	Chat types.IDV7 `json:"chat"`
	// Event is the event or series, and Occurrence the original start of
	// the occurrence of a series.
	Event      *types.IDV7             `json:"event,omitempty"`
	Occurrence *time.Time              `json:"occurrence,omitempty"`
	Kind       repository.ChatCallKind `json:"kind"`
	// Ring tells clients to ring the members: calls of direct chats and
	// groups; channels and topics have huddles that members join.
	Ring         bool              `json:"ring"`
	StartedBy    *types.IDV7       `json:"started_by,omitempty"`
	StartedAt    time.Time         `json:"started_at"`
	EndedAt      *time.Time        `json:"ended_at,omitempty"`
	EndReason    string            `json:"end_reason,omitempty"`
	EndedBy      *types.IDV7       `json:"ended_by,omitempty"`
	Message      *types.IDV7       `json:"message,omitempty"`
	Participants []CallParticipant `json:"participants"`
	// Bots are the integrations' bots invited to the call or in it now,
	// apart from the people; never nil.
	Bots []CallBot `json:"bots"`
	// BotLeft is the bot whose leaving an event tells.
	BotLeft *CallBotLeft `json:"bot_left,omitempty"`
	// CanInviteBot and CanRemoveBot are what its reader may do: events,
	// which everyone gets, do not say.
	CanInviteBot bool `json:"-"`
	CanRemoveBot bool `json:"-"`

	node types.NullIDV7
}

// callPayload is the payload of a call message: the call's state, kept up
// to date when it ends.
type callPayload struct {
	Call     types.IDV7   `json:"call"`
	Kind     string       `json:"kind"`
	State    string       `json:"state"`
	Duration int64        `json:"duration_s,omitempty"`
	People   []types.IDV7 `json:"people,omitempty"`
	// Guests is how many people from outside the workspace took part: they
	// are not named, the message outliving what is kept of them.
	Guests int `json:"guests,omitempty"`
	// Bots are the bots that took part.
	Bots      []types.IDV7 `json:"bots,omitempty"`
	StartedBy *types.IDV7  `json:"started_by,omitempty"`
}

// callDeclinedData is the data of a call.declined event.
type callDeclinedData struct {
	Call types.IDV7 `json:"call"`
	User types.IDV7 `json:"user"`
}

// StartCall starts a call in a chat, or joins the one going on, with a
// device of the actor. Calls of direct chats and groups ring their
// members; channels and topics have huddles. Returns what the device
// needs to join it.
func (i *Instance) StartCall(
	ctx context.Context,
	workspace, chat types.IDV7,
	kind repository.ChatCallKind,
	device string,
	actor Actor,
	tx ...pgx.Tx,
) (CallAccess, error) {
	if err := i.workHours.Check(ctx, workspace, actor.User, workhours.Calls); err != nil {
		return CallAccess{}, err
	}
	if !kind.Valid() {
		return CallAccess{}, ErrInvalidCallKind
	}
	if err := checkDevice(device); err != nil {
		return CallAccess{}, err
	}
	if err := i.checkCallQuota(ctx, workspace); err != nil {
		return CallAccess{}, err
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return CallAccess{}, err
	}
	defer o.rollback(ctx)

	c, err := i.lockForCall(ctx, o, workspace, chat, actor)
	if err != nil {
		return CallAccess{}, err
	}
	if err = i.checkBotReads(ctx, o.tx, c, actor); err != nil {
		return CallAccess{}, err
	}
	row, err := o.q.SelectOngoingChatCall(
		ctx,
		&repository.SelectOngoingChatCallParams{Workspace: workspace, Chat: chat},
	)
	started := false
	switch {
	case db.IsErrNotFound(err):
		if row, err = i.newCall(ctx, o, c, kind, actor); err != nil {
			return CallAccess{}, err
		}
		started = true
	case err != nil:
		i.logger.Warn("failed to look up the ongoing call", zap.Error(err))
		return CallAccess{}, db.Error(err)
	}
	call, err := i.joinCall(ctx, o, row, device, actor.User, !started)
	if err != nil {
		return CallAccess{}, err
	}
	if err = o.commit(ctx); err != nil {
		return CallAccess{}, err
	}
	if started {
		CallsStartedTotal.Inc()
	}
	i.setBotRights(ctx, &call, c, actor.User, false)
	return i.callAccess(ctx, call, row.Node, roomDevice{user: actor.User, device: device})
}

// JoinCall joins an ongoing call of a chat with a device of the actor.
func (i *Instance) JoinCall(
	ctx context.Context,
	workspace, chat, id types.IDV7,
	device string,
	actor Actor,
	tx ...pgx.Tx,
) (CallAccess, error) {
	if err := i.workHours.Check(ctx, workspace, actor.User, workhours.Calls); err != nil {
		return CallAccess{}, err
	}
	if err := checkDevice(device); err != nil {
		return CallAccess{}, err
	}
	if err := i.checkCallQuota(ctx, workspace); err != nil {
		return CallAccess{}, err
	}
	o, c, row, err := i.beginOnCall(ctx, workspace, chat, id, actor, tx)
	if err != nil {
		return CallAccess{}, err
	}
	defer o.rollback(ctx)

	if row.EndedAt.Valid {
		return CallAccess{}, ErrCallEnded
	}
	call, err := i.joinCall(ctx, o, row, device, actor.User, true)
	if err != nil {
		return CallAccess{}, err
	}
	if err = o.commit(ctx); err != nil {
		return CallAccess{}, err
	}
	i.setBotRights(ctx, &call, c, actor.User, false)
	return i.callAccess(ctx, call, row.Node, roomDevice{user: actor.User, device: device})
}

// LeaveCall makes a device of the actor leave a call; the call ends when
// nobody is left in it.
func (i *Instance) LeaveCall(
	ctx context.Context,
	workspace, chat, id types.IDV7,
	device string,
	actor Actor,
	tx ...pgx.Tx,
) error {
	o, _, row, err := i.beginOnCall(ctx, workspace, chat, id, actor, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	if err = i.leaveCall(ctx, o, row, device, actor.User); err != nil {
		return err
	}
	return o.commit(ctx)
}

// leaveCall makes a device of a member leave a call, which ends when no
// member is left in it.
func (i *Instance) leaveCall(
	ctx context.Context,
	o *op,
	row *repository.ChatsCall,
	device string,
	user types.IDV7,
) error {
	left, err := o.q.LeaveChatCall(ctx, &repository.LeaveChatCallParams{
		Workspace: row.Workspace, ID: row.ID, UserID: user, Device: device,
	})
	if err != nil {
		i.logger.Warn("failed to leave call", zap.Error(err))
		return db.Error(err)
	}
	if left == 0 || row.EndedAt.Valid {
		return nil
	}
	remaining, err := o.q.CountChatCallParticipants(ctx, &repository.CountChatCallParticipantsParams{
		Workspace: row.Workspace, ID: row.ID,
	})
	if err != nil {
		i.logger.Warn("failed to count call participants", zap.Error(err))
		return db.Error(err)
	}
	if remaining == 0 {
		return i.endCall(ctx, o, row, repository.ChatCallEndEmpty, &user)
	}
	return i.announceLeft(ctx, o, row, callPerson{user, false})
}

// DeclineCall tells the members that the actor declines a ringing call.
// Declined in a direct chat, the call ends.
func (i *Instance) DeclineCall(ctx context.Context, workspace, chat, id types.IDV7, actor Actor, tx ...pgx.Tx) error {
	o, c, row, err := i.beginOnCall(ctx, workspace, chat, id, actor, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	if row.EndedAt.Valid || !row.Ring {
		return nil
	}
	if err = o.appendEvent(ctx, workspace, chat, EventCallDeclined,
		callDeclinedData{Call: id, User: actor.User}, nil, nil); err != nil {
		return err
	}
	if c.Kind == repository.ChatKindDirect {
		if err = i.endCall(ctx, o, row, repository.ChatCallEndDeclined, &actor.User); err != nil {
			return err
		}
	}
	return o.commit(ctx)
}

// EndCall ends a call for everyone: who started it (`initiator`), the
// chat's admins and workspace admins (`admin`, recorded in the admin log)
// can. The call's EndedBy tells who.
func (i *Instance) EndCall(ctx context.Context, workspace, chat, id types.IDV7, actor Actor, tx ...pgx.Tx) error {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	c, m, err := i.lock(ctx, o, workspace, chat, actor)
	if err != nil {
		return err
	}
	row, err := i.lockCall(ctx, o, c, id)
	if err != nil {
		return err
	}
	own := row.StartedBy.Valid && row.StartedBy.IDV7 == actor.User && m != nil
	if !own && !canManage(c, m, actor) {
		return ErrForbidden
	}
	if row.EndedAt.Valid {
		return nil
	}
	reason := repository.ChatCallEndAdmin
	if own {
		reason = repository.ChatCallEndInitiator
	}
	if err = i.endCall(ctx, o, row, reason, &actor.User); err != nil {
		return err
	}
	if !own {
		if err = i.logAdminAction(ctx, o, c, m, actor, repository.AdminLogActionUpdate, "end_call",
			"call", id.String()); err != nil {
			return err
		}
	}
	return o.commit(ctx)
}

// OngoingCall returns the call going on in a chat, for its readers
// (members, anyone for a public channel), read on the primary: apps read it
// as soon as they hear that it changed.
func (i *Instance) OngoingCall(ctx context.Context, workspace, chat types.IDV7, actor Actor) (Call, error) {
	c, err := i.requireReader(ctx, workspace, chat, actor)
	if err != nil {
		return Call{}, err
	}
	q := i.db.Write().GetRepository()
	row, err := q.SelectOngoingChatCall(ctx, &repository.SelectOngoingChatCallParams{Workspace: workspace, Chat: chat})
	if db.IsErrNotFound(err) {
		return Call{}, ErrNoSuchCall
	}
	if err != nil {
		i.logger.Warn("failed to look up the ongoing call", zap.Error(err))
		return Call{}, db.Error(err)
	}
	calls, err := i.withParticipants(ctx, q, workspace, []*repository.ChatsCall{row})
	if err != nil {
		return Call{}, err
	}
	i.setBotRights(ctx, &calls[0], &c.Chat, actor.User, false)
	return calls[0], nil
}

// Calls returns the calls of a chat, most recent first, for its readers
// (members, anyone for a public channel).
func (i *Instance) Calls(
	ctx context.Context,
	workspace, chat types.IDV7,
	actor Actor,
	offset, limit int32,
) ([]Call, error) {
	if _, err := i.requireReader(ctx, workspace, chat, actor); err != nil {
		return nil, err
	}
	switch {
	case limit <= 0:
		limit = DefaultCallsPage
	case limit > MaxCallsPage:
		limit = MaxCallsPage
	}
	q := i.db.Read().GetRepository()
	rows, err := q.SelectChatCalls(ctx, &repository.SelectChatCallsParams{
		Workspace: workspace, Chat: chat, SkipRows: max(offset, 0), MaxRows: limit,
	})
	if err != nil {
		i.logger.Warn("failed to list calls", zap.Error(err))
		return nil, db.Error(err)
	}
	return i.withParticipants(ctx, q, workspace, rows)
}

// SweepCalls ends the calls nobody answered (missed), the ones going on
// for too long (expired) and those of workspaces that used up their monthly
// call hours (quota), on one instance at a time. Returns how many it ended.
func (i *Instance) SweepCalls(ctx context.Context, now time.Time) (int, error) {
	ended := 0
	_, err := db.RunExclusive(ctx, i.db, callsJob, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := i.db.Write().GetRepository().WithTx(tx).SelectStaleChatCalls(ctx,
			&repository.SelectStaleChatCallsParams{
				MaxBefore:  now.Add(-CallMaxDuration),
				RingBefore: now.Add(-CallRingTimeout),
				MaxRows:    staleCallsBatch,
			})
		if err != nil {
			i.logger.Warn("failed to look up stale calls", zap.Error(err))
			return db.Error(err)
		}
		for _, r := range rows {
			reason := repository.ChatCallEndMissed
			if r.Expired {
				reason = repository.ChatCallEndExpired
			}
			if err = i.endCallBySystem(ctx, []pgx.Tx{tx}, r.Workspace, r.ID, reason); err != nil {
				return err
			}
			ended++
		}
		n, err := i.endOverQuotaCalls(ctx, tx, now)
		ended += n
		return err
	})
	return ended, err
}

// newCall starts a call and posts its call message.
func (i *Instance) newCall(
	ctx context.Context,
	o *op,
	c *Chat,
	kind repository.ChatCallKind,
	actor Actor,
) (*repository.ChatsCall, error) {
	ring := c.Kind == repository.ChatKindDirect || c.Kind == repository.ChatKindGroup
	row, err := o.q.InsertChatCall(ctx, &repository.InsertChatCallParams{
		Workspace: c.Workspace, Chat: c.ID, Kind: kind, StartedBy: types.NewNullIDV7FromIDV7(&actor.User), Ring: ring,
	})
	if err != nil {
		i.logger.Warn("failed to start call", zap.Error(err))
		return nil, db.Error(err)
	}
	message := types.NewIDV7Random()
	payload, err := json.Marshal(callPayload{
		Call: row.ID, Kind: string(kind), State: "ongoing", StartedBy: &actor.User,
	})
	if err != nil {
		return nil, err
	}
	seq, err := o.nextSeq(ctx, c.Workspace, c.ID)
	if err != nil {
		return nil, err
	}
	msgRow, err := o.q.InsertChatMessage(ctx, &repository.InsertChatMessageParams{
		Workspace: c.Workspace, ID: message, Chat: c.ID, Seq: seq,
		Author: types.NewNullIDV7FromIDV7(&actor.User), Kind: repository.ChatMessageKindCall,
		Mentions: []types.IDV7{}, Payload: payload,
	})
	if err != nil {
		i.logger.Warn("failed to post call message", zap.Error(err))
		return nil, db.Error(err)
	}
	if err = i.countMessage(ctx, o, c, nil, seq, actor.User, nil); err != nil {
		return nil, err
	}
	if err = o.writeEvent(ctx, c.Workspace, c.ID, seq, EventMessageCreated,
		messageFromDB(msgRow, false), nil, nil); err != nil {
		return nil, err
	}
	if err = o.q.SetChatCallMessage(ctx, &repository.SetChatCallMessageParams{
		Message: message, Workspace: c.Workspace, ID: row.ID,
	}); err != nil {
		i.logger.Warn("failed to link call message", zap.Error(err))
		return nil, db.Error(err)
	}
	row.Message = types.NewNullIDV7FromIDV7(&message)
	return row, nil
}

// joinCall adds a device of the actor to a call, within the workspace's
// call size, and tells the members: `call.started` for a new call,
// `call.updated` otherwise.
func (i *Instance) joinCall(
	ctx context.Context,
	o *op,
	row *repository.ChatsCall,
	device string,
	user types.IDV7,
	existing bool,
) (Call, error) {
	if err := i.checkCallSize(ctx, o, row, user); err != nil {
		return Call{}, err
	}
	if err := i.placeCall(ctx, o, row); err != nil {
		return Call{}, err
	}
	joined, err := o.q.JoinChatCall(ctx, &repository.JoinChatCallParams{
		Workspace: row.Workspace, ID: row.ID, UserID: user, Device: device,
	})
	if err != nil {
		i.logger.Warn("failed to join call", zap.Error(err))
		return Call{}, db.Error(err)
	}
	calls, err := i.withParticipants(ctx, o.q, row.Workspace, []*repository.ChatsCall{row})
	if err != nil {
		return Call{}, err
	}
	if joined > 0 {
		event := EventCallUpdated
		if !existing {
			event = EventCallStarted
		}
		if err = i.tellCall(ctx, o, calls[0], event); err != nil {
			return Call{}, err
		}
		if err = i.tellHeard(ctx, o, calls[0], callPerson{user, false}, true); err != nil {
			return Call{}, err
		}
	}
	return calls[0], nil
}

// checkCallSize refuses a new person in a call that has as many as the
// workspace allows (its setting, within its quota).
func (i *Instance) checkCallSize(ctx context.Context, o *op, row *repository.ChatsCall, user types.IDV7) error {
	parts, err := o.q.SelectChatCallsParticipants(ctx, &repository.SelectChatCallsParticipantsParams{
		Workspace: row.Workspace, Calls: []types.IDV7{row.ID},
	})
	if err != nil {
		i.logger.Warn("failed to list call participants", zap.Error(err))
		return db.Error(err)
	}
	people := map[types.IDV7]bool{}
	for _, p := range parts {
		if !p.LeftAt.Valid {
			people[p.User] = true
		}
	}
	if people[user] {
		return nil
	}
	maxPeople, err := i.callSizeLimit(ctx, row.Workspace)
	if err != nil {
		return err
	}
	if int64(len(people)) >= maxPeople {
		return ErrCallFull
	}
	return nil
}

// endCall ends a call, updates its call message and tells the members and
// its bots.
func (i *Instance) endCall(
	ctx context.Context,
	o *op,
	row *repository.ChatsCall,
	reason repository.ChatCallEnd,
	by *types.IDV7,
) error {
	ended, err := o.q.EndChatCall(ctx, &repository.EndChatCallParams{
		EndReason: reason, EndedBy: types.NewNullIDV7FromIDV7(by), Workspace: row.Workspace, ID: row.ID,
	})
	if db.IsErrNotFound(err) {
		return nil
	}
	if err != nil {
		i.logger.Warn("failed to end call", zap.Error(err))
		return db.Error(err)
	}
	o.onCommit(func() {
		CallsEndedTotal.Inc(string(reason))
		if ended.EndedAt.Valid {
			CallsDurationSeconds.Observe(ended.EndedAt.Time.Sub(ended.StartedAt).Seconds())
		}
	})
	calls, err := i.withParticipants(ctx, o.q, row.Workspace, []*repository.ChatsCall{ended})
	if err != nil {
		return err
	}
	call := calls[0]
	bots, err := i.endedBots(ctx, o, &call)
	if err != nil {
		return err
	}
	if call.Message != nil {
		if err = i.finishCallMessage(ctx, o, &call, bots); err != nil {
			return err
		}
	}
	return i.tellCall(ctx, o, call, EventCallEnded)
}

// finishCallMessage records how a call went in its call message: its end,
// duration and who took part, the bots apart.
func (i *Instance) finishCallMessage(ctx context.Context, o *op, call *Call, bots []types.IDV7) error {
	var people, guests []types.IDV7
	for _, p := range call.Participants {
		list := &people
		if p.External {
			list = &guests
		}
		if !slices.Contains(*list, p.User) {
			*list = append(*list, p.User)
		}
	}
	payload := callPayload{
		Call: call.ID, Kind: string(call.Kind), State: call.EndReason, People: people, StartedBy: call.StartedBy,
		Guests: len(guests), Bots: bots,
	}
	if call.EndedAt != nil {
		payload.Duration = int64(call.EndedAt.Sub(call.StartedAt).Seconds())
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	msgRow, err := o.q.UpdateChatMessagePayload(ctx, &repository.UpdateChatMessagePayloadParams{
		Payload: data, Workspace: call.Workspace, ID: *call.Message,
	})
	if db.IsErrNotFound(err) {
		return nil
	}
	if err != nil {
		i.logger.Warn("failed to update call message", zap.Error(err))
		return db.Error(err)
	}
	return o.appendEvent(ctx, call.Workspace, call.Chat, EventMessageUpdated, messageFromDB(msgRow, false), nil, nil)
}

// tellCall tells the members of its chat about a call, or, for the call of
// an event, the workspace's calendars.
func (i *Instance) tellCall(ctx context.Context, o *op, call Call, eventType string) error {
	if call.Chat.Zero() {
		return i.tellEventCall(ctx, o, call, eventType)
	}
	return o.appendEvent(ctx, call.Workspace, call.Chat, eventType, call, nil, nil)
}

// announceLeft tells the members that someone left a call with a device.
func (i *Instance) announceLeft(ctx context.Context, o *op, row *repository.ChatsCall, who callPerson) error {
	calls, err := i.withParticipants(ctx, o.q, row.Workspace, []*repository.ChatsCall{row})
	if err != nil {
		return err
	}
	if err = i.tellCall(ctx, o, calls[0], EventCallUpdated); err != nil {
		return err
	}
	return i.tellHeard(ctx, o, calls[0], who, false)
}

// endCallBySystem ends a call nobody in it ended: stale, or out of call
// hours.
func (i *Instance) endCallBySystem(
	ctx context.Context,
	tx []pgx.Tx,
	workspace, id types.IDV7,
	reason repository.ChatCallEnd,
) error {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	row, err := o.q.SelectChatCallForUpdate(
		ctx,
		&repository.SelectChatCallForUpdateParams{Workspace: workspace, ID: id},
	)
	if db.IsErrNotFound(err) {
		return nil
	}
	if err != nil {
		i.logger.Warn("failed to lock call", zap.Error(err))
		return db.Error(err)
	}
	if row.Chat.Valid {
		_, err = i.lockByID(ctx, o, workspace, row.Chat.IDV7)
		if errors.Is(err, ErrNoSuchChat) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	if err = i.endCall(ctx, o, row, reason, nil); err != nil {
		return err
	}
	return o.commit(ctx)
}

// beginOnCall starts a change of a call: the chat locked, the actor a
// member, the call one of the chat's. The caller rolls the returned
// operation back.
func (i *Instance) beginOnCall(
	ctx context.Context,
	workspace, chat, id types.IDV7,
	actor Actor,
	tx []pgx.Tx,
) (*op, *Chat, *repository.ChatsCall, error) {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return nil, nil, nil, err
	}
	c, err := i.lockForCall(ctx, o, workspace, chat, actor)
	var row *repository.ChatsCall
	if err == nil {
		row, err = i.lockCall(ctx, o, c, id)
	}
	if err != nil {
		o.rollback(ctx)
		return nil, nil, nil, err
	}
	return o, c, row, nil
}

// lockForCall locks a chat the actor is a member of, that has calls.
func (i *Instance) lockForCall(ctx context.Context, o *op, workspace, chat types.IDV7, actor Actor) (*Chat, error) {
	c, m, err := i.lock(ctx, o, workspace, chat, actor)
	if err != nil {
		return nil, err
	}
	if !active(m) {
		return nil, ErrNotMember
	}
	if !writable(c) {
		return nil, ErrReadOnly
	}
	return c, nil
}

// lockCall loads and locks a call of a chat.
func (i *Instance) lockCall(ctx context.Context, o *op, c *Chat, id types.IDV7) (*repository.ChatsCall, error) {
	row, err := i.lockCallByID(ctx, o, c.Workspace, id)
	if err != nil {
		return nil, err
	}
	if !row.Chat.Valid || row.Chat.IDV7 != c.ID {
		return nil, ErrNoSuchCall
	}
	return row, nil
}

// lockCallByID loads and locks a call.
func (i *Instance) lockCallByID(
	ctx context.Context,
	o *op,
	workspace, id types.IDV7,
) (*repository.ChatsCall, error) {
	row, err := o.q.SelectChatCallForUpdate(
		ctx,
		&repository.SelectChatCallForUpdateParams{Workspace: workspace, ID: id},
	)
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchCall
	}
	if err != nil {
		i.logger.Warn("failed to lock call", zap.Error(err))
		return nil, db.Error(err)
	}
	return row, nil
}

// withParticipants builds calls with their participants, and the bots of
// those going on.
func (i *Instance) withParticipants(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	rows []*repository.ChatsCall,
) ([]Call, error) {
	if len(rows) == 0 {
		return []Call{}, nil
	}
	ids := make([]types.IDV7, 0, len(rows))
	var withBots []types.IDV7
	for _, r := range rows {
		ids = append(ids, r.ID)
		if !r.EndedAt.Valid && !r.Ring {
			withBots = append(withBots, r.ID)
		}
	}
	parts, err := q.SelectChatCallsParticipants(ctx, &repository.SelectChatCallsParticipantsParams{
		Workspace: workspace, Calls: ids,
	})
	if err != nil {
		i.logger.Warn("failed to list call participants", zap.Error(err))
		return nil, db.Error(err)
	}
	byCall := map[types.IDV7][]CallParticipant{}
	for _, p := range parts {
		byCall[p.Call] = append(byCall[p.Call], CallParticipant{
			User: p.User, Name: p.Name, External: p.External, Device: p.Device, JoinedAt: p.JoinedAt,
			LeftAt: db.ToTimePTR(p.LeftAt),
		})
	}
	bots, err := i.presentBots(ctx, q, workspace, withBots)
	if err != nil {
		return nil, err
	}
	out := make([]Call, 0, len(rows))
	for _, r := range rows {
		call := callFromDB(r, byCall[r.ID])
		call.Bots = nonNil(bots[r.ID])
		out = append(out, call)
	}
	return out, nil
}

func callFromDB(r *repository.ChatsCall, participants []CallParticipant) Call {
	if participants == nil {
		participants = []CallParticipant{}
	}
	call := Call{
		Workspace:    r.Workspace,
		ID:           r.ID,
		Chat:         r.Chat.IDV7,
		Event:        idPTR(r.Event),
		Occurrence:   db.ToTimePTR(r.Occurrence),
		Kind:         r.Kind,
		Ring:         r.Ring,
		StartedBy:    idPTR(r.StartedBy),
		StartedAt:    r.StartedAt,
		EndedAt:      db.ToTimePTR(r.EndedAt),
		EndedBy:      idPTR(r.EndedBy),
		Message:      idPTR(r.Message),
		Participants: participants,
		Bots:         []CallBot{},
		node:         r.Node,
	}
	if r.EndReason.Valid {
		call.EndReason = string(r.EndReason.ChatCallEnd)
	}
	return call
}

func (i *Instance) runCallsJob() {
	t := time.NewTicker(callsPeriod)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			if n, err := i.SweepCalls(i.runningCtx, time.Now()); err != nil {
				i.logger.Warn("call sweep failed", zap.Error(err))
			} else if n > 0 {
				i.logger.Info("ended stale calls", zap.Int("count", n))
			}
		case <-i.runningCtx.Done():
			return
		}
	}
}

// checkDevice checks a device identifier: the client's own, telling its
// devices apart in a call. The SFU writes it in the session descriptions
// it sends to everyone in the call: no line break, space or the like.
func checkDevice(device string) error {
	if device == "" || len(device) > maxDeviceLength {
		return ErrInvalidDevice
	}
	for _, c := range device {
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !letter && !strings.ContainsRune("-_.:", c) {
			return ErrInvalidDevice
		}
	}
	return nil
}
