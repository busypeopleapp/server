package chats_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// expectCallHours expects `n` reads of a workspace quota of `hours` call
// hours a month.
func expectCallHours(t *testing.T, m *mocks, ws types.IDV7, hours int32, n int) {
	t.Helper()
	planID := types.NewIDV7Random()
	w := wsMocks.NewWorkspace(t)
	w.On("Plan").Return(types.NewNullIDV7FromIDV7(&planID)).Times(n)
	m.workspaces.On("Get", mock.Anything, ws).Return(w, nil).Times(n)
	m.plans.On("Get", mock.Anything, planID).
		Return(plans.PlanFromDB(&repository.Plan{ID: planID, CallHours: db.FromInt4(hours)}), nil).
		Times(n)
}

// expectCallUsage expects the sum of a workspace's call time this month.
func expectCallUsage(m *mocks, ws types.IDV7, used time.Duration, ongoing int64) {
	m.read.ExpectQuery("-- name: SelectWorkspaceCallUsage").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), ws, pgxmock.AnyArg()).
		WillReturnRows(m.read.NewRows([]string{"used_s", "ongoing"}).AddRow(int64(used.Seconds()), ongoing))
}

func TestMonthStart(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		chats.MonthStart(time.Date(2026, 11, 27, 13, 4, 5, 0, time.UTC)))
	// 00:30 in Paris on December 1st is still November in UTC.
	assert.Equal(t, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		chats.MonthStart(time.Date(2026, 12, 1, 0, 30, 0, 0, paris)))
}

func TestInstance_CallHours(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	direct := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
		visibility: repository.ChatVisibilityClosed}

	t.Run("no call starts or is joined once the month's hours are used up", func(t *testing.T) {
		i, m := getInstance(t)
		expectCallHours(t, m, ws, 10, 2)
		expectCallUsage(m, ws, 10*time.Hour, 0)
		_, err := i.StartCall(t.Context(), ws, direct.id, repository.ChatCallKindVideo, "web", chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrCallQuota)

		expectCallUsage(m, ws, 10*time.Hour+time.Minute, 1)
		_, err = i.JoinCall(t.Context(), ws, direct.id, types.NewIDV7Random(), "web", chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrCallQuota)
	})

	t.Run("the room token ends the room at the call's share of the hours left", func(t *testing.T) {
		i, m := getInstance(t)
		i.UseEmbeddedSFU("wss://api.test/sfu")
		call := testCall{ws: ws, id: types.NewIDV7Random(), chat: direct.id, startedBy: other, ring: true}
		// Call hours, the size check, then both again for the room token.
		expectCallHours(t, m, ws, 10, 4)
		expectCallUsage(m, ws, 0, 1)
		m.write.ExpectBegin()
		expectLock(m, direct, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectOngoingChatCall").WithArgs(ws, direct.id).WillReturnRows(call.rows(m.write))
		m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(ws, []types.IDV7{call.id}).
			WillReturnRows(participants(m.write, ws, call.id, other))
		m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceCallMaxParticipants).
			Return(int64(25), nil).
			Twice()
		m.write.ExpectExec("-- name: JoinChatCall").WithArgs(ws, call.id, me, "web").
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(ws, []types.IDV7{call.id}).
			WillReturnRows(participants(m.write, ws, call.id, other, me))
		expectMessageEvent(m, direct, 4, chats.EventCallUpdated, true)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		// 4 h used, by 2 calls going on: this one gets half of the 6 h left.
		expectCallUsage(m, ws, 4*time.Hour, 2)
		for _, key := range []settings.Key{chats.SettingsCallSFUURL, chats.SettingsCallICEURLs, chats.SettingsCallTURNSecret} {
			m.settings.On("GetString", mock.Anything, chats.SettingsCategory, key).Return("", nil)
		}
		m.settings.On("GetString", mock.Anything, chats.SettingsCategory, chats.SettingsCallSFUSecret).
			Return("embedded", nil)

		access, err := i.StartCall(t.Context(), ws, direct.id, repository.ChatCallKindVideo, "web",
			chats.Actor{User: me})
		require.NoError(t, err)
		require.NotNil(t, access.SFU)
		claims, err := chats.VerifyRoomToken("embedded", access.SFU.Token, time.Now())
		require.NoError(t, err)
		assert.InDelta(t, time.Now().Add(3*time.Hour).Unix(), claims.EndsAt, 5)
	})

	t.Run("the sweep ends the calls of workspaces past their hours", func(t *testing.T) {
		i, m := getInstance(t)
		now := time.Now()
		call := testCall{ws: ws, id: types.NewIDV7Random(), chat: direct.id, startedBy: me, ring: true}
		m.write.ExpectBegin()
		m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("chats.calls").
			WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
		m.write.ExpectQuery("-- name: SelectStaleChatCalls").WithArgs(anyArgs(3)...).
			WillReturnRows(m.write.NewRows([]string{"workspace", "id", "expired"}))
		since := chats.MonthStart(now)
		m.write.ExpectQuery("-- name: SelectOverQuotaChatCalls").
			WithArgs(int32(100), now, since, since.Add(-chats.CallMaxDuration)).
			WillReturnRows(m.write.NewRows([]string{"workspace", "id"}).AddRow(ws, call.id))
		expectQuotaEnd(m, direct, call)
		m.write.ExpectCommit()

		n, err := i.SweepCalls(t.Context(), now)
		require.NoError(t, err)
		assert.Equal(t, 1, n)
	})

	t.Run("the SFU reaching the end of a room's hours ends its call", func(t *testing.T) {
		i, m := getInstance(t)
		call := testCall{ws: ws, id: types.NewIDV7Random(), chat: direct.id, startedBy: me, ring: true}
		m.write.ExpectBegin()
		expectQuotaEnd(m, direct, call)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		env, err := messages.NewEnvelope(string(broker.ChannelNormal),
			messages.NewCallQuotaReached(ws, direct.id, call.id), types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, i.HandleCallQuotaReached(t.Context(), nil, env))
	})
}

func TestInstance_EndCallByInitiator(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	group := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}
	i, m := getInstance(t)
	call := testCall{ws: ws, id: types.NewIDV7Random(), chat: group.id, startedBy: me}
	m.write.ExpectBegin()
	expectLock(m, group, me, repository.ChatMemberRoleMember)
	m.write.ExpectQuery("-- name: SelectChatCallForUpdate").WithArgs(ws, call.id).WillReturnRows(call.rows(m.write))
	ended := call
	ended.ended = repository.ChatCallEndInitiator
	m.write.ExpectQuery("-- name: EndChatCall").
		WithArgs(repository.ChatCallEndInitiator, types.NewNullIDV7FromIDV7(&me), ws, call.id).
		WillReturnRows(ended.rows(m.write))
	m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(ws, []types.IDV7{call.id}).
		WillReturnRows(participants(m.write, ws, call.id, me))
	expectMessageEvent(m, group, 3, chats.EventCallEnded, true)
	m.write.ExpectCommit()
	expectFlush(m, 1)
	endedTotal := testhelpers.WatchMetric(t, "bp_chats_calls_ended_total", "reason", "initiator")
	require.NoError(t, i.EndCall(t.Context(), ws, group.id, call.id, chats.Actor{User: me}))
	endedTotal(1)
}

// expectQuotaEnd expects a call ended by the server as out of call hours.
func expectQuotaEnd(m *mocks, c testChat, call testCall) {
	m.write.ExpectQuery("-- name: SelectChatCallForUpdate").WithArgs(c.ws, call.id).WillReturnRows(call.rows(m.write))
	m.write.ExpectQuery("-- name: SelectChatForUpdate").WithArgs(c.ws, c.id).WillReturnRows(c.rows(m.write))
	ended := call
	ended.ended = repository.ChatCallEndQuota
	m.write.ExpectQuery("-- name: EndChatCall").WithArgs(repository.ChatCallEndQuota, types.NullIDV7{}, c.ws, call.id).
		WillReturnRows(ended.rows(m.write))
	m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(c.ws, []types.IDV7{call.id}).
		WillReturnRows(participants(m.write, c.ws, call.id))
	expectMessageEvent(m, c, 9, chats.EventCallEnded, true)
}
