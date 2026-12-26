package chats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
)

// Live events of the calls of calendar events, next to the calendars'
// own: identifiers only, whoever may see the event reads its call.
const (
	EventEventCallStarted = "event.call_started"
	EventEventCallUpdated = "event.call_updated"
	EventEventCallEnded   = "event.call_ended"
)

// EventTarget is what a call belongs to when it is not a chat's: a calendar
// event, or the occurrence of a series starting (originally) at
// `Occurrence`.
type EventTarget struct {
	Workspace  types.IDV7
	Event      types.IDV7
	Occurrence *time.Time
}

// eventCallData is what the live events of an event's call say.
type eventCallData struct {
	Calendar   types.IDV7 `json:"calendar"`
	Event      types.IDV7 `json:"event"`
	Occurrence *time.Time `json:"occurrence,omitempty"`
	Call       types.IDV7 `json:"call"`
	// BotLeft is the bot whose leaving the event tells.
	BotLeft *CallBotLeft `json:"bot_left,omitempty"`
}

// StartEventCall starts the call of an event, or joins the one going on,
// with a device of a member. Who may, and when, is checked by the
// calendars. [ErrDisabled] when the workspace has no chats, which calls are
// a part of.
func (i *Instance) StartEventCall(
	ctx context.Context,
	t EventTarget,
	kind repository.ChatCallKind,
	device string,
	user types.IDV7,
) (CallAccess, error) {
	if !kind.Valid() {
		return CallAccess{}, ErrInvalidCallKind
	}
	return i.eventCall(ctx, t, &kind, device, user)
}

// JoinEventCall joins the call going on of an event with a device of a
// member: [ErrNoSuchCall] without one.
func (i *Instance) JoinEventCall(
	ctx context.Context,
	t EventTarget,
	device string,
	user types.IDV7,
) (CallAccess, error) {
	return i.eventCall(ctx, t, nil, device, user)
}

// LeaveEventCall makes a device of a member leave the call of an event; it
// ends when no member is left in it. Nothing to do once it ended.
func (i *Instance) LeaveEventCall(ctx context.Context, t EventTarget, device string, user types.IDV7) error {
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
	if err = i.leaveCall(ctx, o, row, device, user); err != nil {
		return err
	}
	return o.commit(ctx)
}

// EndEventCall ends the call of an event for everyone: who started it can
// (`initiator`), and who may anyway, `manager` (`admin`): [ErrForbidden]
// for anyone else. Nothing to do once it ended.
func (i *Instance) EndEventCall(ctx context.Context, t EventTarget, user types.IDV7, manager bool) error {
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
	reason := repository.ChatCallEndAdmin
	switch {
	case row.StartedBy.Valid && row.StartedBy.IDV7 == user:
		reason = repository.ChatCallEndInitiator
	case !manager:
		return ErrForbidden
	}
	if err = i.endCall(ctx, o, row, reason, &user); err != nil {
		return err
	}
	return o.commit(ctx)
}

// EventCalls returns the calls going on of an event, or of the occurrences
// of a series, by start, read on the primary.
func (i *Instance) EventCalls(ctx context.Context, workspace, event types.IDV7) ([]Call, error) {
	q := i.db.Write().GetRepository()
	rows, err := q.SelectOngoingEventCalls(ctx,
		&repository.SelectOngoingEventCallsParams{Workspace: workspace, Event: event})
	if err != nil {
		i.logger.Warn("failed to list the calls of an event", zap.Error(err))
		return nil, db.Error(err)
	}
	return i.withParticipants(ctx, q, workspace, rows)
}

// EndEventCalls ends the calls going on of an event that has no call any
// more, in the transaction of that change, by `user`: those of all of it,
// of the occurrence of the target, or, with `following`, of that one and
// the following ones.
func (i *Instance) EndEventCalls(
	ctx context.Context,
	tx pgx.Tx,
	t EventTarget,
	following bool,
	user types.IDV7,
) error {
	o, err := i.begin(ctx, []pgx.Tx{tx})
	if err != nil {
		return err
	}
	rows, err := o.q.SelectOngoingEventCalls(ctx,
		&repository.SelectOngoingEventCallsParams{Workspace: t.Workspace, Event: t.Event})
	if err != nil {
		i.logger.Warn("failed to list the calls of an event", zap.Error(err))
		return db.Error(err)
	}
	for _, r := range rows {
		if !t.covers(r.Occurrence.Time, following) {
			continue
		}
		if err = i.endCall(ctx, o, r, repository.ChatCallEndAdmin, &user); err != nil {
			return err
		}
	}
	return nil
}

// MoveEventCalls gives the calls of a series, from the occurrence of the
// target on, to the series that goes on from there.
func (i *Instance) MoveEventCalls(ctx context.Context, tx pgx.Tx, t EventTarget, to types.IDV7) error {
	if t.Occurrence == nil {
		return nil
	}
	if err := i.db.Write().GetRepository().WithTx(tx).MoveEventCalls(ctx, &repository.MoveEventCallsParams{
		ToEvent: to, Workspace: t.Workspace, FromEvent: t.Event, RangeFrom: *t.Occurrence,
	}); err != nil {
		i.logger.Warn("failed to move the calls of a series", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// eventCall joins the call of an event, and starts it, of this kind, when
// there is none; without `kind`, [ErrNoSuchCall] then.
func (i *Instance) eventCall(
	ctx context.Context,
	t EventTarget,
	kind *repository.ChatCallKind,
	device string,
	user types.IDV7,
) (CallAccess, error) {
	if err := i.RequireEnabled(ctx, t.Workspace); err != nil {
		return CallAccess{}, err
	}
	if err := i.workHours.Check(ctx, t.Workspace, user, workhours.Calls); err != nil {
		return CallAccess{}, err
	}
	if err := checkDevice(device); err != nil {
		return CallAccess{}, err
	}
	if err := i.checkCallQuota(ctx, t.Workspace); err != nil {
		return CallAccess{}, err
	}
	o, err := i.begin(ctx, nil)
	if err != nil {
		return CallAccess{}, err
	}
	defer o.rollback(ctx)

	if _, err = o.q.LockEventForCall(ctx, &repository.LockEventForCallParams{
		Workspace: t.Workspace, Event: t.Event,
	}); db.IsErrNotFound(err) {
		return CallAccess{}, ErrNoSuchCall
	} else if err != nil {
		i.logger.Warn("failed to lock an event", zap.Error(err))
		return CallAccess{}, db.Error(err)
	}
	row, err := i.lockEventCall(ctx, o, t)
	started := false
	if errors.Is(err, ErrNoSuchCall) && kind != nil {
		started = true
		if row, err = o.q.InsertEventCall(ctx, &repository.InsertEventCallParams{
			Workspace: t.Workspace, Event: t.Event, Occurrence: db.FromTimePTR(t.Occurrence), Kind: *kind,
			StartedBy: user,
		}); err != nil {
			i.logger.Warn("failed to start the call of an event", zap.Error(err))
			err = db.Error(err)
		}
	}
	if err != nil {
		return CallAccess{}, err
	}
	call, err := i.joinCall(ctx, o, row, device, user, !started)
	if err == nil && started {
		call, err = i.inviteAttendees(ctx, o, row, call)
	}
	if err != nil {
		return CallAccess{}, err
	}
	if err = o.commit(ctx); err != nil {
		return CallAccess{}, err
	}
	if started {
		CallsStartedTotal.Inc()
	}
	return i.callAccess(ctx, call, row.Node, roomDevice{user: user, device: device})
}

// lockEventCall loads and locks the call going on of an event.
func (i *Instance) lockEventCall(ctx context.Context, o *op, t EventTarget) (*repository.ChatsCall, error) {
	row, err := o.q.SelectOngoingEventCall(ctx, &repository.SelectOngoingEventCallParams{
		Workspace: t.Workspace, Event: t.Event, Occurrence: db.FromTimePTR(t.Occurrence),
	})
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchCall
	}
	if err != nil {
		i.logger.Warn("failed to look up the call of an event", zap.Error(err))
		return nil, db.Error(err)
	}
	return row, nil
}

// leaveEventCallByID makes a device the SFU lost leave the call of an
// event.
func (i *Instance) leaveEventCallByID(
	ctx context.Context,
	tx pgx.Tx,
	workspace, id, user types.IDV7,
	device string,
) error {
	o, err := i.begin(ctx, []pgx.Tx{tx})
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	row, err := i.lockCallByID(ctx, o, workspace, id)
	if errors.Is(err, ErrNoSuchCall) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = i.leaveCall(ctx, o, row, device, user); err != nil {
		return err
	}
	return o.commit(ctx)
}

// tellEventCall publishes a change of an event's call to the workspace's
// calendars, and its end to the SFU. Nothing to tell the calendars once the
// event is gone.
func (i *Instance) tellEventCall(ctx context.Context, o *op, call Call, eventType string) error {
	if eventType == EventCallEnded {
		if err := i.publishCall(ctx, o, broker.ChannelChat,
			messages.NewCallEnded(call.Workspace, call.ID, call.EndReason), call.Workspace); err != nil {
			return err
		}
	}
	if call.Event == nil {
		return nil
	}
	calendar, err := o.q.SelectEventCalendar(ctx, &repository.SelectEventCalendarParams{
		Workspace: call.Workspace, Event: *call.Event,
	})
	if db.IsErrNotFound(err) {
		return nil
	}
	if err != nil {
		i.logger.Warn("failed to find the calendar of a call", zap.Error(err))
		return db.Error(err)
	}
	data, err := json.Marshal(eventCallData{
		Calendar: calendar, Event: *call.Event, Occurrence: call.Occurrence, Call: call.ID,
		BotLeft: call.BotLeft,
	})
	if err != nil {
		return fmt.Errorf("failed to encode a live calendar event: %w", err)
	}
	live := map[string]string{
		EventCallStarted: EventEventCallStarted, EventCallUpdated: EventEventCallUpdated,
		EventCallEnded: EventEventCallEnded,
	}[eventType]
	return i.publishCall(ctx, o, broker.ChannelCalendars,
		messages.NewCalendarEvent(call.Workspace, calendar, live, data), call.Workspace)
}

// publishCall publishes a message about a call, routed by workspace, in the
// transaction of its change.
func (i *Instance) publishCall(
	ctx context.Context,
	o *op,
	channel broker.Channel,
	message messages.Message,
	workspace types.IDV7,
) error {
	id, err := i.broker.Publish(ctx, channel, message, broker.WithTX(o.tx), broker.WithRoutingKey(workspace.String()))
	if err != nil {
		return fmt.Errorf("failed to publish a change of a call: %w", err)
	}
	o.flush = append(o.flush, id)
	return nil
}

// covers tells whether the call of an occurrence is one of the target: of
// all of the event, of that occurrence, or, with `following`, of that one
// and the following ones.
func (t EventTarget) covers(occurrence time.Time, following bool) bool {
	at := t.Occurrence
	return at == nil || occurrence.Equal(*at) || following && occurrence.After(*at)
}
