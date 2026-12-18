package chats_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// eventCalls runs the calls of an event on real SQL, and keeps what is
// published.
type eventCalls struct {
	*chats.Instance

	m        *mocks
	tx       pgx.Tx
	ws       types.IDV7
	calendar types.IDV7
	event    types.IDV7
	ada, bob types.IDV7
	events   []messages.Message
}

func newEventCalls(t *testing.T) *eventCalls {
	t.Helper()
	tx := testhelpers.RealDBTx(t)
	i, m := getInstanceWithDB(t, db.NewDB(tx, tx))
	f := &eventCalls{
		Instance: i, m: m, tx: tx, ws: types.NewIDV7Random(), calendar: types.NewIDV7Random(),
		ada: types.NewIDV7Random(), bob: types.NewIDV7Random(),
	}
	f.exec(t, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, f.ws, f.ws.String())
	for _, u := range []types.IDV7{f.ada, f.bob} {
		f.exec(t, `INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
			u, u.String()+"@busy.test")
	}
	f.exec(t, `INSERT INTO calendars (workspace, id, kind, owner, name, visibility)
		VALUES ($1, $2, 'personal', $3, 'Work', 'public')`, f.ws, f.calendar, f.ada)
	f.event = f.newEvent(t)
	m.workspaces.On("Get", mock.Anything, f.ws).Return(testhelpers.GetTestWorkspace(t), nil).Maybe()
	m.workspaceSettings.On("Int", mock.Anything, f.ws, chats.WorkspaceCallMaxParticipants).
		Return(int64(1), nil).Maybe()
	for _, key := range []settings.Key{
		chats.SettingsCallSFUURL, chats.SettingsCallSFUSecret, chats.SettingsCallICEURLs, chats.SettingsCallTURNSecret,
	} {
		m.settings.On("GetString", mock.Anything, chats.SettingsCategory, key).Return("secret", nil).Maybe()
	}
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			msg, _ := args.Get(2).(messages.Message)
			f.events = append(f.events, msg)
		}).Return(types.NewIDV7Random(), nil).Maybe()
	m.broker.EXPECT().Flush(mock.Anything, mock.Anything).Maybe()
	m.broker.EXPECT().Flush(mock.Anything, mock.Anything, mock.Anything).Maybe()
	return f
}

func (f *eventCalls) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.tx.Exec(context.Background(), sql, args...)
	require.NoError(t, err, sql)
}

func (f *eventCalls) newEvent(t *testing.T) types.IDV7 {
	t.Helper()
	id := types.NewIDV7Random()
	f.exec(t, `INSERT INTO calendars_events (workspace, id, calendar, uid, starts_at, ends_at, time_zone, title,
		created_by, call_enabled) VALUES ($1, $2, $3, $4, NOW(), NOW() + INTERVAL '1 hour', 'UTC', 'Review', $5, TRUE)`,
		f.ws, id, f.calendar, id.String(), f.ada)
	return id
}

func (f *eventCalls) target(at *time.Time) chats.EventTarget {
	return chats.EventTarget{Workspace: f.ws, Event: f.event, Occurrence: at}
}

func (f *eventCalls) start(t *testing.T, at *time.Time, user types.IDV7) chats.CallAccess {
	t.Helper()
	a, err := f.StartEventCall(t.Context(), f.target(at), repository.ChatCallKindVideo, "web", user)
	require.NoError(t, err)
	return a
}

// live are the types of the live events published since the last call, in
// order, and the reasons calls ended for.
func (f *eventCalls) live(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, e := range f.events {
		switch e := e.(type) {
		case *messages.CalendarEvent:
			assert.Equal(t, f.calendar, e.CalendarID)
			out = append(out, e.EventType)
		case *messages.CallEnded:
			out = append(out, "sfu "+e.Reason)
		default:
			t.Errorf("unexpected message %T", e)
		}
	}
	f.events = nil
	return out
}

func (f *eventCalls) ongoing(t *testing.T, event types.IDV7) []chats.Call {
	t.Helper()
	calls, err := f.EventCalls(t.Context(), f.ws, event)
	require.NoError(t, err)
	return calls
}

func Test_EventCalls_SQL(t *testing.T) {
	t.Run("started once, joined, left by all", func(t *testing.T) {
		f := newEventCalls(t)
		_, err := f.JoinEventCall(t.Context(), f.target(nil), "web", f.bob)
		require.ErrorIs(t, err, chats.ErrNoSuchCall)

		a := f.start(t, nil, f.ada)
		require.NotNil(t, a.SFU)
		require.NotNil(t, a.Call.Event)
		assert.Equal(t, f.event, *a.Call.Event)
		assert.Zero(t, a.Call.Chat)
		claims, err := chats.VerifyRoomToken("secret", a.SFU.Token, time.Now())
		require.NoError(t, err)
		assert.Equal(t, a.Call.ID, claims.Call)
		assert.Equal(t, []string{chats.EventEventCallStarted}, f.live(t))

		again := f.start(t, nil, f.ada)
		assert.Equal(t, a.Call.ID, again.Call.ID, "the call going on")
		assert.Empty(t, f.live(t))

		_, err = f.JoinEventCall(t.Context(), f.target(nil), "web", f.bob)
		require.ErrorIs(t, err, chats.ErrCallFull, "the workspace's size limit")

		calls := f.ongoing(t, f.event)
		require.Len(t, calls, 1)
		assert.Len(t, calls[0].Participants, 1)

		require.NoError(t, f.LeaveEventCall(t.Context(), f.target(nil), "web", f.ada))
		assert.Equal(t, []string{"sfu empty", chats.EventEventCallEnded}, f.live(t))
		assert.Empty(t, f.ongoing(t, f.event))
		require.NoError(t, f.LeaveEventCall(t.Context(), f.target(nil), "web", f.ada))

		next := f.start(t, nil, f.bob)
		assert.NotEqual(t, a.Call.ID, next.Call.ID, "it may start again")
	})

	t.Run("ended by who started it or a manager", func(t *testing.T) {
		f := newEventCalls(t)
		f.start(t, nil, f.bob)
		f.live(t)
		require.ErrorIs(t, f.EndEventCall(t.Context(), f.target(nil), f.ada, false), chats.ErrForbidden)
		require.NoError(t, f.EndEventCall(t.Context(), f.target(nil), f.ada, true))
		assert.Equal(t, []string{"sfu admin", chats.EventEventCallEnded}, f.live(t))
		require.NoError(t, f.EndEventCall(t.Context(), f.target(nil), f.ada, true), "over already")

		f.start(t, nil, f.bob)
		f.live(t)
		require.NoError(t, f.EndEventCall(t.Context(), f.target(nil), f.bob, false))
		assert.Equal(t, []string{"sfu initiator", chats.EventEventCallEnded}, f.live(t))
	})

	t.Run("not without chats, nor for an event that is gone", func(t *testing.T) {
		f := newEventCalls(t)
		gone := chats.EventTarget{Workspace: f.ws, Event: types.NewIDV7Random()}
		_, err := f.StartEventCall(t.Context(), gone, repository.ChatCallKindVideo, "web", f.ada)
		require.ErrorIs(t, err, chats.ErrNoSuchCall)
		_, err = f.StartEventCall(t.Context(), f.target(nil), "hologram", "web", f.ada)
		require.ErrorIs(t, err, chats.ErrInvalidCallKind)
		f.m.chatsOff = true
		_, err = f.StartEventCall(t.Context(), f.target(nil), repository.ChatCallKindVideo, "web", f.ada)
		require.ErrorIs(t, err, chats.ErrDisabled)
	})

	t.Run("each occurrence of a series has its own", func(t *testing.T) {
		f := newEventCalls(t)
		first := time.Now().UTC().Truncate(time.Second)
		days := []time.Time{first, first.AddDate(0, 0, 1), first.AddDate(0, 0, 2), first.AddDate(0, 0, 3)}
		for _, at := range days {
			f.start(t, &at, f.ada)
		}
		require.Len(t, f.ongoing(t, f.event), 4)

		// This and the following ones become another series.
		other := f.newEvent(t)
		require.NoError(t, f.MoveEventCalls(t.Context(), f.tx, f.target(&days[3]), other))
		assert.Len(t, f.ongoing(t, f.event), 3)
		moved := f.ongoing(t, other)
		require.Len(t, moved, 1)
		assert.True(t, days[3].Equal(*moved[0].Occurrence))

		f.live(t)
		require.NoError(t, f.EndEventCalls(t.Context(), f.tx, f.target(&days[0]), false, f.ada))
		assert.Equal(t, []string{"sfu admin", chats.EventEventCallEnded}, f.live(t))
		assert.Len(t, f.ongoing(t, f.event), 2)
		require.NoError(t, f.EndEventCalls(t.Context(), f.tx, f.target(&days[1]), true, f.ada))
		assert.Empty(t, f.ongoing(t, f.event))
		require.NoError(t, f.EndEventCalls(t.Context(), f.tx,
			chats.EventTarget{Workspace: f.ws, Event: other}, false, f.ada))
		assert.Empty(t, f.ongoing(t, other))
	})

	t.Run("left by a device the media server lost", func(t *testing.T) {
		f := newEventCalls(t)
		a := f.start(t, nil, f.ada)
		f.live(t)
		env, err := messages.NewEnvelope(string(broker.ChannelChat), messages.NewCallDeviceLeft(
			f.ws, a.Call.Chat, a.Call.ID, f.ada, "web", false), types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, f.HandleCallDeviceLeft(t.Context(), f.tx, env))
		assert.Equal(t, []string{"sfu empty", chats.EventEventCallEnded}, f.live(t))
		require.NoError(t, f.HandleCallDeviceLeft(t.Context(), f.tx, env))
	})

	t.Run("swept once its event is gone, not as missed", func(t *testing.T) {
		f := newEventCalls(t)
		a := f.start(t, nil, f.ada)
		f.exec(t, `UPDATE chats_calls SET started_at = NOW() - INTERVAL '10 minutes' WHERE id = $1`, a.Call.ID)
		f.live(t)
		_, err := f.SweepCalls(t.Context(), time.Now())
		require.NoError(t, err)
		assert.Len(t, f.ongoing(t, f.event), 1, "alone in it, for a while")

		f.exec(t, `DELETE FROM calendars_events WHERE id = $1`, f.event)
		_, err = f.SweepCalls(t.Context(), time.Now())
		require.NoError(t, err)
		var over bool
		require.NoError(t, f.tx.QueryRow(t.Context(),
			`SELECT ended_at IS NOT NULL FROM chats_calls WHERE id = $1`, a.Call.ID).Scan(&over))
		assert.True(t, over)
		live := f.live(t)
		require.Len(t, live, 1, "nobody to tell but the media server")
		assert.Contains(t, live[0], "sfu ")
	})
}
