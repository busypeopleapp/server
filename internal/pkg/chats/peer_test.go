package chats_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

// expectDirectMembers expects the lookup of a direct chat's two members.
func expectDirectMembers(conn pgxmock.PgxConnIface, c testChat, members ...types.IDV7) {
	rows := conn.NewRows([]string{"user"})
	for _, u := range members {
		rows.AddRow(u)
	}
	conn.ExpectQuery("-- name: SelectChatMemberIDs").WithArgs(c.ws, c.id).WillReturnRows(rows)
}

// peerIn reads the `peer` of a chat event's data.
func peerIn(t *testing.T, data []byte) *types.IDV7 {
	t.Helper()
	var d struct {
		Peer *types.IDV7 `json:"peer"`
	}
	require.NoError(t, json.Unmarshal(data, &d))
	return d.Peer
}

func TestInstance_DirectPeer(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	direct := func(state repository.ChatState) testChat {
		return testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
			visibility: repository.ChatVisibilityClosed, state: state}
	}

	t.Run("each member reads the other as peer", func(t *testing.T) {
		c := direct(repository.ChatStateOpen)
		for _, tc := range []struct{ reader, peer types.IDV7 }{{me, other}, {other, me}} {
			i, m := getInstance(t)
			expectGet(m, c, tc.reader, repository.ChatMemberRoleMember, 2)
			expectDirectMembers(m.read, c, me, other)
			out, err := i.Get(t.Context(), ws, c.id, chats.Actor{User: tc.reader})
			require.NoError(t, err)
			require.NotNil(t, out.Peer)
			assert.Equal(t, tc.peer, *out.Peer)
			assert.Nil(t, out.Members)
		}
	})

	t.Run("a closed direct chat whose peer left still names them", func(t *testing.T) {
		i, m := getInstance(t)
		c := direct(repository.ChatStateClosed)
		expectGet(m, c, me, repository.ChatMemberRoleMember, 2)
		expectDirectMembers(m.read, c, me, other)
		out, err := i.Get(t.Context(), ws, c.id, chats.Actor{User: me})
		require.NoError(t, err)
		assert.Equal(t, repository.ChatStateClosed, out.State)
		require.NotNil(t, out.Peer)
		assert.Equal(t, other, *out.Peer)
	})

	t.Run("a direct chat whose peer was erased has no peer", func(t *testing.T) {
		i, m := getInstance(t)
		// Their membership erased: the reader is alone in it, but it is not
		// a chat with oneself.
		c := direct(repository.ChatStateClosed)
		expectGet(m, c, me, repository.ChatMemberRoleMember, 1)
		expectDirectMembers(m.read, c, me)
		out, err := i.Get(t.Context(), ws, c.id, chats.Actor{User: me})
		require.NoError(t, err)
		assert.Nil(t, out.Peer)
	})

	t.Run("the chat list tells a chat with oneself from one whose peer was erased", func(t *testing.T) {
		i, m := getInstance(t)
		erased := direct(repository.ChatStateClosed)
		self := direct(repository.ChatStateOpen)
		self.directKey = me.String() + ":" + me.String()
		columns := append(append(append([]string{}, chatColumns...), memberColumns...), "members_count", "peer")
		member := func(c testChat) []any {
			return []any{ws, c.id, me, repository.ChatMemberRoleMember, time.Now(), int64(0),
				repository.ChatNotifyAll, pgtype.Timestamptz{}, false, false, false}
		}
		rows := m.read.NewRows(columns).
			AddRow(append(append(erased.values(), member(erased)...), int64(1), types.NullIDV7{})...).
			AddRow(append(append(self.values(), member(self)...), int64(1), types.NullIDV7{})...)
		m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(true, nil)
		m.read.ExpectQuery("-- name: SelectUserChats").WithArgs(anyArgs(6)...).WillReturnRows(rows)

		list, err := i.ListMine(t.Context(), ws, me, chats.ListParams{})
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Nil(t, list[0].Peer)
		require.NotNil(t, list[1].Peer)
		assert.Equal(t, me, *list[1].Peer)
	})

	t.Run("a workspace admin who is not a member gets both members", func(t *testing.T) {
		i, m := getInstance(t)
		admin := types.NewIDV7Random()
		c := direct(repository.ChatStateOpen)
		expectGet(m, c, admin, "", 2)
		expectDirectMembers(m.read, c, me, other)
		out, err := i.Get(t.Context(), ws, c.id, chats.Actor{User: admin, WorkspaceAdmin: true})
		require.NoError(t, err)
		assert.Nil(t, out.Peer)
		assert.ElementsMatch(t, []types.IDV7{me, other}, out.Members)
	})

	t.Run("groups and channels have no peer", func(t *testing.T) {
		for _, c := range []testChat{
			{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup, visibility: repository.ChatVisibilityClosed},
			{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
				visibility: repository.ChatVisibilityPublic, name: "general"},
		} {
			i, m := getInstance(t)
			expectGet(m, c, me, repository.ChatMemberRoleMember, 3)
			out, err := i.Get(t.Context(), ws, c.id, chats.Actor{User: me})
			require.NoError(t, err)
			assert.Nil(t, out.Peer)
			assert.Nil(t, out.Members)
		}
	})

	t.Run("the chat list names the peer of direct chats only", func(t *testing.T) {
		i, m := getInstance(t)
		closedDirect := direct(repository.ChatStateClosed)
		group := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
			visibility: repository.ChatVisibilityClosed}
		columns := append(append(append([]string{}, chatColumns...), memberColumns...), "members_count", "peer")
		member := func(c testChat) []any {
			return []any{ws, c.id, me, repository.ChatMemberRoleMember, time.Now(), int64(0),
				repository.ChatNotifyAll, pgtype.Timestamptz{}, false, false, false}
		}
		rows := m.read.NewRows(columns).
			AddRow(append(append(closedDirect.values(), member(closedDirect)...), int64(2),
				types.NewNullIDV7FromIDV7(&other))...).
			AddRow(append(append(group.values(), member(group)...), int64(3), types.NullIDV7{})...)
		m.workspaceSettings.On("Bool", mock.Anything, ws, chats.WorkspacePrivateEnabled).Return(true, nil)
		m.read.ExpectQuery("-- name: SelectUserChats").WithArgs(anyArgs(6)...).WillReturnRows(rows)

		list, err := i.ListMine(t.Context(), ws, me, chats.ListParams{})
		require.NoError(t, err)
		require.Len(t, list, 2)
		require.NotNil(t, list[0].Peer)
		assert.Equal(t, other, *list[0].Peer)
		assert.Nil(t, list[1].Peer)
	})

	t.Run("catch-up gives a direct chat's peer to the reader", func(t *testing.T) {
		i, m := getInstance(t)
		c := direct(repository.ChatStateOpen)
		values := c.values()
		values[12] = int64(3)
		m.read.ExpectQuery("-- name: SelectChat :one").WithArgs(ws, c.id).
			WillReturnRows(m.read.NewRows(chatCountColumns).AddRow(append(values, int64(2))...))
		expectMembership(m.read, c, me, repository.ChatMemberRoleMember)
		expectDirectMembers(m.read, c, me, other)
		m.workspaceSettings.On("Int", mock.Anything, ws, chats.WorkspaceEventsRetentionMonths).Return(int64(3), nil)
		m.read.ExpectQuery("-- name: SelectChatFirstEventSeq").WithArgs(ws, c.id, pgxmock.AnyArg()).
			WillReturnRows(m.read.NewRows([]string{"first_seq"}).AddRow(int64(1)))
		data := []byte(`{"kind":"direct","visibility":"closed","state":"open","members_can_invite":false,` +
			`"members":["` + me.String() + `","` + other.String() + `"]}`)
		m.read.ExpectQuery("-- name: SelectChatEventsAfter").WithArgs(anyArgs(6)...).
			WillReturnRows(m.read.NewRows([]string{"workspace", "id", "chat", "seq", "type", "data", "recipients",
				"created_at"}).AddRow(ws, types.NewIDV7Random(), c.id, int64(1), chats.EventChatCreated, data,
				[]types.IDV7(nil), time.Now()))

		list, _, err := i.Events(t.Context(), ws, c.id, chats.Actor{User: me}, 0, 10)
		require.NoError(t, err)
		require.Len(t, list, 1)
		peer := peerIn(t, list[0].Data)
		require.NotNil(t, peer)
		assert.Equal(t, other, *peer)
	})
}

func TestInstance_DeliverDirectPeer(t *testing.T) {
	ws, chat, a, b := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)

	var deliver func(context.Context, pgxTx, *messages.Envelope) error
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeChatEvent, mock.Anything).
		Run(func(args mock.Arguments) { deliver, _ = args.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, mock.Anything, mock.Anything).
		Return(nil).Maybe()
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Return().Maybe()
	m.realtime.On("HandleClientFrames", realtime.FrameTyping, mock.Anything).Return().Once()
	m.realtime.On("RemoveClientFrames", realtime.FrameTyping).Return().Maybe()
	m.realtime.On("SetWatchChecker", mock.Anything).Return().Maybe()
	m.realtime.On("Watchers", mock.Anything, mock.Anything).Return(nil).Maybe()
	m.settings.On("GetInt64", mock.Anything, mock.Anything, mock.Anything).Return(int64(12), assert.AnError).Maybe()
	m.write.ExpectBegin().WillReturnError(assert.AnError).Maybe()
	require.NoError(t, i.Start())
	t.Cleanup(i.Stop)

	m.realtime.On("HasWorkspace", ws).Return(true)
	m.read.ExpectQuery("-- name: SelectChatMemberIDs").WithArgs(ws, chat).
		WillReturnRows(m.read.NewRows([]string{"user"}).AddRow(a).AddRow(b))
	frameFor := func(peer types.IDV7) any {
		return mock.MatchedBy(func(f realtime.Frame) bool {
			var e chats.Event
			if json.Unmarshal(f.Data, &e) != nil {
				return false
			}
			p := peerIn(t, e.Data)
			return p != nil && *p == peer
		})
	}
	// Each member gets a frame of their own, naming the other.
	m.realtime.On("SendToUsers", ws, []types.IDV7{a}, frameFor(b)).Return().Once()
	m.realtime.On("SendToUsers", ws, []types.IDV7{b}, frameFor(a)).Return().Once()

	data := []byte(`{"kind":"direct","visibility":"closed","state":"closed","members_can_invite":false,` +
		`"members":["` + a.String() + `","` + b.String() + `"]}`)
	env, err := messages.NewEnvelope(broker.ChannelChat.String(),
		messages.NewChatEvent(ws, chat, 9, chats.EventChatUpdated, data, nil, nil), types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, deliver(t.Context(), nil, env))
}
