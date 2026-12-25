package chats_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

var (
	callColumns = []string{
		"workspace", "id", "chat", "kind", "started_by", "started_at", "ended_at", "message", "ring", "end_reason",
		"ended_by", "event", "occurrence", "node",
	}
	participantColumns = []string{"workspace", "call", "user", "device", "joined_at", "left_at", "name", "external"}
)

// testCall describes a call row for the mocks.
type testCall struct {
	ws, id, chat types.IDV7
	startedBy    types.IDV7
	ring         bool
	ended        repository.ChatCallEnd
	message      *types.IDV7
	node         *types.IDV7
}

func (tc testCall) rows(conn pgxmock.PgxConnIface) *pgxmock.Rows {
	endedAt, reason := pgtype.Timestamptz{}, repository.NullChatCallEnd{}
	if tc.ended != "" {
		endedAt = db.FromTime(time.Now())
		reason = repository.NullChatCallEnd{ChatCallEnd: tc.ended, Valid: true}
	}
	return conn.NewRows(callColumns).
		AddRow(tc.ws, tc.id, types.NewNullIDV7FromIDV7(&tc.chat), repository.ChatCallKindAudio,
			types.NewNullIDV7FromIDV7(&tc.startedBy), time.Now().Add(-time.Minute), endedAt,
			types.NewNullIDV7FromIDV7(tc.message),
			tc.ring, reason, types.NullIDV7{}, types.NullIDV7{}, pgtype.Timestamptz{},
			types.NewNullIDV7FromIDV7(tc.node))
}

func participants(conn pgxmock.PgxConnIface, ws, call types.IDV7, users ...types.IDV7) *pgxmock.Rows {
	rows := conn.NewRows(participantColumns)
	for _, u := range users {
		rows.AddRow(ws, call, u, "web", time.Now(), pgtype.Timestamptz{}, "", false)
	}
	return rows
}

// expectAccess lets a device into a room of an SFU, and gives the claims it
// is let in with once it is.
func expectAccess(m *mocks, node types.IDV7) *roomtoken.Claims {
	claims := &roomtoken.Claims{}
	m.callNodes.EXPECT().Access(mock.Anything, node, mock.Anything).
		RunAndReturn(func(_ context.Context, _ types.IDV7, c roomtoken.Claims) (callnodes.RoomAccess, error) {
			*claims = c
			return callnodes.RoomAccess{URL: "wss://sfu.test", Token: "token"}, nil
		}).Once()
	return claims
}

func TestTURNCredentials(t *testing.T) {
	user, err := types.NewIDV7("01900000-0000-7000-8000-0000000000a1")
	require.NoError(t, err)
	username, credential := chats.TURNCredentials("turn-secret", user, time.Unix(1767225600, 0))
	assert.Equal(t, "1767225600:01900000-0000-7000-8000-0000000000a1", username)
	// Computed independently: base64(HMAC-SHA1(secret, username)).
	assert.Equal(t, "SQMUBXiJ8UaPHnXvozDQwxTHH4U=", credential)
}

func TestInstance_StartCall(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	direct := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
		visibility: repository.ChatVisibilityClosed}

	t.Run("bad kind or device", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.StartCall(t.Context(), ws, direct.id, "hologram", "web", chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrInvalidCallKind)
		for _, device := range []string{"", strings.Repeat("a", 65), "a\r\na=x", "a b", "é"} {
			_, err = i.StartCall(
				t.Context(),
				ws,
				direct.id,
				repository.ChatCallKindAudio,
				device,
				chats.Actor{User: me},
			)
			require.ErrorIs(t, err, chats.ErrInvalidDevice)
		}
	})

	t.Run("a new call is placed, rings, posts its call message and gives the servers", func(t *testing.T) {
		i, m := getInstance(t)
		node := types.NewIDV7Random()
		call := testCall{ws: ws, id: types.NewIDV7Random(), chat: direct.id, startedBy: me, ring: true}
		m.write.ExpectBegin()
		expectLock(m, direct, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectOngoingChatCall").WithArgs(ws, direct.id).WillReturnError(errNoRows)
		m.write.ExpectQuery("-- name: InsertChatCall").
			WithArgs(ws, direct.id, repository.ChatCallKindAudio, types.NewNullIDV7FromIDV7(&me), true).
			WillReturnRows(call.rows(m.write))
		m.write.ExpectQuery("-- name: NextChatSeq").WithArgs(ws, direct.id).
			WillReturnRows(m.write.NewRows([]string{"last_seq"}).AddRow(int64(3)))
		m.write.ExpectQuery("-- name: InsertChatMessage :one").WithArgs(anyArgs(15)...).
			WillReturnRows(testMessage{ws: ws, chat: direct.id, seq: 3, author: &me, kind: repository.ChatMessageKindCall}.rows(m.write))
		m.write.ExpectExec("-- name: TouchChatLastMessage").WithArgs(ws, direct.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: UpdateChatMemberRead").WithArgs(int64(3), ws, direct.id, me).
			WillReturnRows(m.write.NewRows([]string{"last_read_seq"}).AddRow(int64(3)))
		expectMessageEvent(m, direct, 3, chats.EventMessageCreated, false)
		m.write.ExpectExec("-- name: SetChatCallMessage").WithArgs(pgxmock.AnyArg(), ws, call.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(ws, []types.IDV7{call.id}).
			WillReturnRows(participants(m.write, ws, call.id))
		// The size check, then the room token.
		m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceCallMaxParticipants).
			Return(int64(25), nil).
			Twice()
		// Call hours, the size check, then both again for the room token.
		for range 4 {
			expectNoQuota(t, m, ws)
		}
		m.callNodes.EXPECT().Place(mock.Anything, mock.Anything).Return(&node, nil).Once()
		m.write.ExpectExec("-- name: SetChatCallNode").WithArgs(node, ws, call.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		claims := expectAccess(m, node)
		m.write.ExpectExec("-- name: JoinChatCall").WithArgs(ws, call.id, me, "web").
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(ws, []types.IDV7{call.id}).
			WillReturnRows(participants(m.write, ws, call.id, me))
		expectMessageEvent(m, direct, 4, chats.EventCallStarted, true)
		m.write.ExpectCommit()
		expectFlush(m, 2)
		m.settings.On("GetString", mock.Anything, chats.SettingsCategory, chats.SettingsCallICEURLs).
			Return("stun:stun.test:3478, turn:turn.test:3478?transport=udp,bogus", nil)
		m.settings.On("GetString", mock.Anything, chats.SettingsCategory, chats.SettingsCallTURNSecret).Return("t", nil)

		started := testhelpers.WatchMetric(t, "bp_chats_calls_started_total")
		access, err := i.StartCall(
			t.Context(),
			ws,
			direct.id,
			repository.ChatCallKindAudio,
			"web",
			chats.Actor{User: me},
		)
		require.NoError(t, err)
		started(1)
		assert.True(t, access.Call.Ring)
		require.NotNil(t, access.SFU)
		assert.Equal(t, "wss://sfu.test", access.SFU.URL)
		assert.Equal(t, "token", access.SFU.Token)
		assert.Equal(t, call.id, claims.Call)
		assert.Equal(t, me, claims.User)
		assert.Equal(t, int64(25), claims.MaxPeople)
		require.Len(t, access.ICEServers, 2)
		assert.Equal(t, []string{"stun:stun.test:3478"}, access.ICEServers[0].URLs)
		assert.Empty(t, access.ICEServers[0].Credential)
		assert.NotEmpty(t, access.ICEServers[1].Credential)
	})

	t.Run("joining the call going on keeps its SFU", func(t *testing.T) {
		i, m := getInstance(t)
		node := types.NewIDV7Random()
		call := testCall{ws: ws, id: types.NewIDV7Random(), chat: direct.id, startedBy: other, ring: true, node: &node}
		claims := expectAccess(m, node)
		m.write.ExpectBegin()
		expectLock(m, direct, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectOngoingChatCall").WithArgs(ws, direct.id).WillReturnRows(call.rows(m.write))
		m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(ws, []types.IDV7{call.id}).
			WillReturnRows(participants(m.write, ws, call.id, other))
		m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceCallMaxParticipants).
			Return(int64(25), nil).
			Twice()
		// Call hours, the size check, then both again for the room token.
		for range 4 {
			expectNoQuota(t, m, ws)
		}
		m.write.ExpectExec("-- name: JoinChatCall").WithArgs(ws, call.id, me, "web").
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(ws, []types.IDV7{call.id}).
			WillReturnRows(participants(m.write, ws, call.id, other, me))
		expectMessageEvent(m, direct, 4, chats.EventCallUpdated, true)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		for _, key := range []settings.Key{chats.SettingsCallICEURLs, chats.SettingsCallTURNSecret} {
			m.settings.On("GetString", mock.Anything, chats.SettingsCategory, key).Return("", nil)
		}

		access, err := i.StartCall(
			t.Context(),
			ws,
			direct.id,
			repository.ChatCallKindAudio,
			"web",
			chats.Actor{User: me},
		)
		require.NoError(t, err)
		require.NotNil(t, access.SFU)
		assert.Equal(t, call.id, claims.Call)
	})

	for name, c := range map[string]struct{ placed, want error }{
		"no SFU registered: the call has no media server": {},
		"no SFU can take the call: it does not start":     {callnodes.ErrNoMediaServer, chats.ErrNoMediaServer},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			call := testCall{ws: ws, id: types.NewIDV7Random(), chat: direct.id, startedBy: other, ring: true}
			m.write.ExpectBegin()
			expectLock(m, direct, me, repository.ChatMemberRoleMember)
			m.write.ExpectQuery("-- name: SelectOngoingChatCall").WithArgs(ws, direct.id).
				WillReturnRows(call.rows(m.write))
			m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(ws, []types.IDV7{call.id}).
				WillReturnRows(participants(m.write, ws, call.id, other))
			m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceCallMaxParticipants).
				Return(int64(25), nil).Once()
			// Call hours, then the size check.
			for range 2 {
				expectNoQuota(t, m, ws)
			}
			m.callNodes.EXPECT().Place(mock.Anything, mock.Anything).Return(nil, c.placed).Once()
			if c.placed == nil {
				m.write.ExpectExec("-- name: JoinChatCall").WithArgs(ws, call.id, me, "web").
					WillReturnResult(pgxmock.NewResult("INSERT", 1))
				m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(ws, []types.IDV7{call.id}).
					WillReturnRows(participants(m.write, ws, call.id, other, me))
				expectMessageEvent(m, direct, 4, chats.EventCallUpdated, true)
				m.write.ExpectCommit()
				expectFlush(m, 1)
				m.settings.On("GetString", mock.Anything, chats.SettingsCategory, mock.Anything).Return("", nil)
			} else {
				m.write.ExpectRollback()
			}
			access, err := i.StartCall(t.Context(), ws, direct.id, repository.ChatCallKindAudio, "web",
				chats.Actor{User: me})
			require.ErrorIs(t, err, c.want)
			assert.Nil(t, access.SFU)
		})
	}

	t.Run("private chats have calls", func(t *testing.T) {
		i, m := getInstance(t)
		// Archived, so the call stops at the next check: past the private one.
		private := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
			visibility: repository.ChatVisibilityPrivate, state: repository.ChatStateArchived, epoch: new(int64(0))}
		m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(true, nil)
		expectNoQuota(t, m, ws)
		m.write.ExpectBegin()
		expectLock(m, private, me, repository.ChatMemberRoleMember)
		m.write.ExpectRollback()
		_, err := i.StartCall(t.Context(), ws, private.id, repository.ChatCallKindAudio, "web", chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrReadOnly)
	})

	t.Run("a call full for the quota takes nobody new", func(t *testing.T) {
		i, m := getInstance(t)
		call := testCall{ws: ws, id: types.NewIDV7Random(), chat: direct.id, startedBy: other, ring: true}
		m.write.ExpectBegin()
		expectLock(m, direct, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectOngoingChatCall").WithArgs(ws, direct.id).WillReturnRows(call.rows(m.write))
		m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(ws, []types.IDV7{call.id}).
			WillReturnRows(participants(m.write, ws, call.id, other, types.NewIDV7Random()))
		m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceCallMaxParticipants).
			Return(int64(25), nil).
			Once()
		// Read for the call hours (none), then the call size.
		planID := types.NewIDV7Random()
		w := wsMocks.NewWorkspace(t)
		w.On("Plan").Return(types.NewNullIDV7FromIDV7(&planID)).Twice()
		m.workspaces.On("Get", mock.Anything, ws).Return(w, nil).Twice()
		m.plans.On("Get", mock.Anything, planID).
			Return(plans.PlanFromDB(&repository.Plan{ID: planID, CallParticipants: db.FromInt4(2)}), nil).
			Twice()
		m.write.ExpectRollback()
		_, err := i.StartCall(t.Context(), ws, direct.id, repository.ChatCallKindAudio, "web", chats.Actor{User: me})
		require.ErrorIs(t, err, chats.ErrCallFull)
	})
}

func TestInstance_LeaveCall(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	group := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}

	t.Run("the last one leaving ends the call and settles its message", func(t *testing.T) {
		i, m := getInstance(t)
		message := types.NewIDV7Random()
		call := testCall{
			ws:        ws,
			id:        types.NewIDV7Random(),
			chat:      group.id,
			startedBy: me,
			ring:      true,
			message:   &message,
		}
		m.write.ExpectBegin()
		expectLock(m, group, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatCallForUpdate").WithArgs(ws, call.id).WillReturnRows(call.rows(m.write))
		m.write.ExpectExec("-- name: LeaveChatCall").WithArgs(ws, call.id, me, "web").
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: CountChatCallParticipants").WithArgs(ws, call.id).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(0)))
		ended := call
		ended.ended = repository.ChatCallEndEmpty
		m.write.ExpectQuery("-- name: EndChatCall").
			WithArgs(repository.ChatCallEndEmpty, types.NewNullIDV7FromIDV7(&me), ws, call.id).
			WillReturnRows(ended.rows(m.write))
		m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(ws, []types.IDV7{call.id}).
			WillReturnRows(participants(m.write, ws, call.id, me))
		m.write.ExpectQuery("-- name: UpdateChatMessagePayload").WithArgs(pgxmock.AnyArg(), ws, message).
			WillReturnRows(testMessage{ws: ws, id: message, chat: group.id, seq: 2, author: &me,
				kind: repository.ChatMessageKindCall}.rows(m.write))
		expectMessageEvent(m, group, 5, chats.EventMessageUpdated, true)
		expectMessageEvent(m, group, 6, chats.EventCallEnded, true)
		m.write.ExpectCommit()
		expectFlush(m, 2)
		require.NoError(t, i.LeaveCall(t.Context(), ws, group.id, call.id, "web", chats.Actor{User: me}))
	})

	t.Run("a call of another chat does not exist here", func(t *testing.T) {
		i, m := getInstance(t)
		call := testCall{ws: ws, id: types.NewIDV7Random(), chat: types.NewIDV7Random(), startedBy: me}
		m.write.ExpectBegin()
		expectLock(m, group, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatCallForUpdate").WithArgs(ws, call.id).WillReturnRows(call.rows(m.write))
		m.write.ExpectRollback()
		require.ErrorIs(
			t,
			i.LeaveCall(t.Context(), ws, group.id, call.id, "web", chats.Actor{User: me}),
			chats.ErrNoSuchCall,
		)
	})
}

func TestInstance_EndCall(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	group := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}
	i, m := getInstance(t)
	call := testCall{ws: ws, id: types.NewIDV7Random(), chat: group.id, startedBy: other}
	m.write.ExpectBegin()
	expectLock(m, group, me, repository.ChatMemberRoleMember)
	m.write.ExpectQuery("-- name: SelectChatCallForUpdate").WithArgs(ws, call.id).WillReturnRows(call.rows(m.write))
	m.write.ExpectRollback()
	require.ErrorIs(t, i.EndCall(t.Context(), ws, group.id, call.id, chats.Actor{User: me}), chats.ErrForbidden)
}

func TestInstance_SweepCalls(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	direct := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
		visibility: repository.ChatVisibilityClosed}
	now := time.Now()
	i, m := getInstance(t)
	call := testCall{ws: ws, id: types.NewIDV7Random(), chat: direct.id, startedBy: me, ring: true}
	m.write.ExpectBegin()
	m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("chats.calls").
		WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
	m.write.ExpectQuery("-- name: SelectStaleChatCalls").
		WithArgs(now.Add(-chats.CallMaxDuration), now.Add(-chats.CallRingTimeout), int32(100)).
		WillReturnRows(m.write.NewRows([]string{"workspace", "id", "expired"}).AddRow(ws, call.id, false))
	m.write.ExpectQuery("-- name: SelectChatCallForUpdate").WithArgs(ws, call.id).WillReturnRows(call.rows(m.write))
	m.write.ExpectQuery("-- name: SelectChatForUpdate").WithArgs(ws, direct.id).WillReturnRows(direct.rows(m.write))
	missed := call
	missed.ended = repository.ChatCallEndMissed
	m.write.ExpectQuery("-- name: EndChatCall").WithArgs(repository.ChatCallEndMissed, types.NullIDV7{}, ws, call.id).
		WillReturnRows(missed.rows(m.write))
	m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(ws, []types.IDV7{call.id}).
		WillReturnRows(participants(m.write, ws, call.id, me))
	expectMessageEvent(m, direct, 7, chats.EventCallEnded, true)
	since := chats.MonthStart(now)
	m.write.ExpectQuery("-- name: SelectOverQuotaChatCalls").
		WithArgs(int32(100), now, since, since.Add(-chats.CallMaxDuration)).
		WillReturnRows(m.write.NewRows([]string{"workspace", "id"}))
	m.write.ExpectCommit()

	n, err := i.SweepCalls(t.Context(), now)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}
